package kernelhost

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	mDNS "github.com/miekg/dns"
)

// dnsBackup remembers the system DNS servers of the active network service
// before TUN mode redirects them to the local relay.
type dnsBackup struct {
	Service string   `json:"service"`
	Servers []string `json:"servers"`
}

func systemDNSBackupPath(spec Spec) string {
	return filepath.Join(filepath.Dir(spec.ConfigPath), "system-dns-backup.json")
}

// restoreSystemDNSBackup restores a backup left behind by a crashed helper.
func restoreSystemDNSBackup(spec Spec) {
	if runtime.GOOS != "darwin" {
		return
	}
	path := systemDNSBackupPath(spec)
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var b dnsBackup
	if err := json.Unmarshal(raw, &b); err == nil && b.Service != "" {
		_ = applyDNSServers(b.Service, b.Servers)
	}
	_ = os.Remove(path)
}

func activeNetworkService() (string, error) {
	out, err := exec.Command("/sbin/route", "-n", "get", "default").Output()
	if err != nil {
		return "", fmt.Errorf("查询默认网卡失败：%w", err)
	}
	iface := ""
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "interface:") {
			iface = strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
			break
		}
	}
	if iface == "" {
		return "", fmt.Errorf("未找到默认网卡")
	}
	ports, err := exec.Command("/usr/sbin/networksetup", "-listallhardwareports").Output()
	if err != nil {
		return "", fmt.Errorf("枚举网络服务失败：%w", err)
	}
	var currentPort string
	for _, line := range strings.Split(string(ports), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Hardware Port:") {
			currentPort = strings.TrimSpace(strings.TrimPrefix(line, "Hardware Port:"))
			continue
		}
		if strings.HasPrefix(line, "Device:") && currentPort != "" {
			device := strings.TrimSpace(strings.TrimPrefix(line, "Device:"))
			if device == iface {
				return currentPort, nil
			}
		}
	}
	return "", fmt.Errorf("未找到网卡 %s 对应的网络服务", iface)
}

func currentDNSServers(service string) ([]string, error) {
	out, err := exec.Command("/usr/sbin/networksetup", "-getdnsservers", service).Output()
	if err != nil {
		return nil, fmt.Errorf("读取 DNS 设置失败：%w", err)
	}
	text := strings.TrimSpace(string(out))
	if text == "" || strings.Contains(text, "There aren't any DNS Servers") {
		return nil, nil
	}
	var servers []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			servers = append(servers, line)
		}
	}
	return servers, nil
}

func applyDNSServers(service string, servers []string) error {
	args := []string{"-setdnsservers", service}
	if len(servers) == 0 {
		args = append(args, "Empty")
	} else {
		args = append(args, servers...)
	}
	out, err := exec.Command("/usr/sbin/networksetup", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("设置系统 DNS 失败：%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// systemDNSRelay listens on 127.0.0.1:53 and forwards queries to the running
// sing-box Clash API DNS endpoint, so the system resolver gets the same
// fake-ip answers that the TUN kernel uses.
type systemDNSRelay struct {
	mu         sync.Mutex
	controller string
	secret     string
	client     *http.Client
	udp        net.PacketConn
	tcp        net.Listener
	closeOnce  sync.Once
}

func startSystemDNSRelay(controller, secret string) (*systemDNSRelay, error) {
	udp, err := net.ListenPacket("udp", "127.0.0.1:53")
	if err != nil {
		return nil, fmt.Errorf("监听本地 DNS UDP 端口失败：%w", err)
	}
	tcp, err := net.Listen("tcp", "127.0.0.1:53")
	if err != nil {
		_ = udp.Close()
		return nil, fmt.Errorf("监听本地 DNS TCP 端口失败：%w", err)
	}
	r := &systemDNSRelay{
		controller: controller,
		secret:     secret,
		client:     &http.Client{Timeout: 5 * time.Second},
		udp:        udp,
		tcp:        tcp,
	}
	go r.serveUDP()
	go r.serveTCP()
	return r, nil
}

func (r *systemDNSRelay) setController(controller, secret string) {
	r.mu.Lock()
	r.controller = controller
	r.secret = secret
	r.mu.Unlock()
}

func (r *systemDNSRelay) Close() {
	r.closeOnce.Do(func() {
		_ = r.udp.Close()
		_ = r.tcp.Close()
	})
}

func (r *systemDNSRelay) serveUDP() {
	buf := make([]byte, 65535)
	for {
		n, addr, err := r.udp.ReadFrom(buf)
		if err != nil {
			return
		}
		packet := append([]byte(nil), buf[:n]...)
		go func() {
			var req mDNS.Msg
			if err := req.Unpack(packet); err != nil {
				return
			}
			resp := r.exchange(&req)
			out, err := resp.Pack()
			if err != nil {
				return
			}
			_, _ = r.udp.WriteTo(out, addr)
		}()
	}
}

func (r *systemDNSRelay) serveTCP() {
	for {
		conn, err := r.tcp.Accept()
		if err != nil {
			return
		}
		go r.handleTCP(conn)
	}
}

func (r *systemDNSRelay) handleTCP(conn net.Conn) {
	defer conn.Close()
	for {
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		var lenBuf [2]byte
		if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
			return
		}
		size := int(lenBuf[0])<<8 | int(lenBuf[1])
		if size <= 0 || size > 65535 {
			return
		}
		packet := make([]byte, size)
		if _, err := io.ReadFull(conn, packet); err != nil {
			return
		}
		var req mDNS.Msg
		if err := req.Unpack(packet); err != nil {
			return
		}
		resp := r.exchange(&req)
		out, err := resp.Pack()
		if err != nil {
			return
		}
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		frame := append([]byte{byte(len(out) >> 8), byte(len(out))}, out...)
		if _, err := conn.Write(frame); err != nil {
			return
		}
	}
}

type clashDNSResponse struct {
	Status int `json:"Status"`
	Answer []struct {
		Name string `json:"name"`
		Type uint16 `json:"type"`
		TTL  uint32 `json:"TTL"`
		Data string `json:"data"`
	} `json:"Answer"`
}

func (r *systemDNSRelay) exchange(req *mDNS.Msg) *mDNS.Msg {
	resp := new(mDNS.Msg)
	resp.SetReply(req)
	resp.RecursionAvailable = true
	if len(req.Question) == 0 {
		resp.Rcode = mDNS.RcodeFormatError
		return resp
	}
	q := req.Question[0]
	qtype, ok := mDNS.TypeToString[q.Qtype]
	if !ok {
		qtype = strconv.Itoa(int(q.Qtype))
	}
	r.mu.Lock()
	controller, secret := r.controller, r.secret
	r.mu.Unlock()
	queryURL := "http://" + controller + "/dns/query?name=" + url.QueryEscape(strings.TrimSuffix(q.Name, ".")) + "&type=" + url.QueryEscape(qtype)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, queryURL, nil)
	if err != nil {
		resp.Rcode = mDNS.RcodeServerFailure
		return resp
	}
	if secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+secret)
	}
	httpResp, err := r.client.Do(httpReq)
	if err != nil {
		resp.Rcode = mDNS.RcodeServerFailure
		return resp
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, httpResp.Body)
		resp.Rcode = mDNS.RcodeServerFailure
		return resp
	}
	var parsed clashDNSResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&parsed); err != nil {
		resp.Rcode = mDNS.RcodeServerFailure
		return resp
	}
	resp.Rcode = parsed.Status
	for _, ans := range parsed.Answer {
		typeName, ok := mDNS.TypeToString[ans.Type]
		if !ok {
			continue
		}
		rr, err := mDNS.NewRR(fmt.Sprintf("%s %d IN %s %s", ans.Name, ans.TTL, typeName, ans.Data))
		if err != nil {
			continue
		}
		resp.Answer = append(resp.Answer, rr)
	}
	return resp
}

func (s *hostState) enableSystemDNS(controller, secret string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	s.dnsMu.Lock()
	defer s.dnsMu.Unlock()
	if s.dnsRelay != nil {
		s.dnsRelay.setController(controller, secret)
		return nil
	}
	relay, err := startSystemDNSRelay(controller, secret)
	if err != nil {
		return err
	}
	backupPath := systemDNSBackupPath(s.spec)
	service := ""
	var original []string
	if raw, err := os.ReadFile(backupPath); err == nil {
		var b dnsBackup
		if json.Unmarshal(raw, &b) == nil && b.Service != "" {
			service = b.Service
		}
	}
	if service == "" {
		service, err = activeNetworkService()
		if err != nil {
			relay.Close()
			return err
		}
		original, err = currentDNSServers(service)
		if err != nil {
			relay.Close()
			return err
		}
		raw, err := json.MarshalIndent(dnsBackup{Service: service, Servers: original}, "", "  ")
		if err != nil {
			relay.Close()
			return err
		}
		if err := os.WriteFile(backupPath, raw, 0o600); err != nil {
			relay.Close()
			return newSystemDNSError(err)
		}
	}
	if err := applyDNSServers(service, []string{"127.0.0.1"}); err != nil {
		relay.Close()
		_ = os.Remove(backupPath)
		return err
	}
	s.dnsRelay = relay
	return nil
}

func newSystemDNSError(err error) error {
	return fmt.Errorf("写入系统 DNS 备份失败：%w", err)
}

func (s *hostState) disableSystemDNS() {
	s.dnsMu.Lock()
	defer s.dnsMu.Unlock()
	if s.dnsRelay != nil {
		s.dnsRelay.Close()
		s.dnsRelay = nil
	}
	if runtime.GOOS == "darwin" {
		restoreSystemDNSBackup(s.spec)
	}
}
