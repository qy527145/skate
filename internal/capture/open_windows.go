//go:build windows

package capture

func openURL(url string) error {
	return command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
