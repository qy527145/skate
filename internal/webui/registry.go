package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"skate/internal/app"
)

var (
	ctxType = reflect.TypeOf((*context.Context)(nil)).Elem()
	errType = reflect.TypeOf((*error)(nil)).Elem()
)

// Registry maps "Service.Method" names to bound Go service methods and calls
// them over JSON without depending on mygo's desktop IPC.
type Registry struct {
	methods map[string]*method
}

type method struct {
	fn          reflect.Value
	hasCtx      bool
	params      []reflect.Type
	streams     []bool
	resultIsErr bool
	hasResult   bool
}

// NewRegistry binds the same services the desktop app exposes through mygo,
// using identical service and method names so the generated frontend client
// works unchanged.
func NewRegistry(core *app.Core) (*Registry, error) {
	r := &Registry{methods: map[string]*method{}}
	for name, svc := range map[string]any{
		"AppService":          app.NewAppService(core),
		"SettingsService":     app.NewSettingsService(core),
		"NodesService":        app.NewNodesService(core),
		"RuntimeService":      app.NewRuntimeService(core),
		"ProbeService":        app.NewProbeService(core),
		"StrategiesService":   app.NewStrategiesService(core),
		"GroupsService":       app.NewGroupsService(core),
		"RuleSetService":      app.NewRuleSetService(core),
		"RuleTemplateService": app.NewRuleTemplateService(core),
		"RuleTestService":     app.NewRuleTestService(core),
		"CaptureService":      app.NewCaptureService(core),
		"RewriteService":      app.NewRewriteService(core),
		"DiagnosticsService":  app.NewDiagnosticsService(core),
		"DataService":         app.NewDataService(core),
		"UpdateService":       app.NewUpdateService(core),
		"DesktopService":      desktopService{},
	} {
		if err := r.register(name, svc); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// desktopService is the server-side stand-in for desktop-only integration.
type desktopService struct{}

func (desktopService) OpenAtLogin() bool { return false }
func (desktopService) SetOpenAtLogin(bool) error {
	return errors.New("Web 模式不支持开机自启设置")
}
func (desktopService) Quit() {}

func (r *Registry) register(service string, svc any) error {
	v := reflect.ValueOf(svc)
	if !v.IsValid() {
		return fmt.Errorf("cannot bind nil service %s", service)
	}
	t := v.Type()
	for i := 0; i < t.NumMethod(); i++ {
		sm := t.Method(i)
		m, err := newMethod(v.Method(i))
		if err != nil {
			return fmt.Errorf("%s.%s: %w", service, sm.Name, err)
		}
		r.methods[service+"."+sm.Name] = m
	}
	return nil
}

func newMethod(fn reflect.Value) (*method, error) {
	ft := fn.Type()
	m := &method{fn: fn}
	start := 0
	if ft.NumIn() > 0 && ft.In(0) == ctxType {
		m.hasCtx = true
		start = 1
	}
	for i := start; i < ft.NumIn(); i++ {
		p := ft.In(i)
		isStream := p.Kind() == reflect.Func && p.NumIn() == 1 && p.NumOut() == 1 && p.Out(0) == errType
		m.params = append(m.params, p)
		m.streams = append(m.streams, isStream)
	}
	switch ft.NumOut() {
	case 0:
	case 1:
		m.hasResult = true
		if ft.Out(0) == errType {
			m.resultIsErr = true
		}
	case 2:
		if ft.Out(1) != errType {
			return nil, errors.New("the second result must be an error")
		}
		m.hasResult = true
	default:
		return nil, errors.New("methods may return at most a value and an error")
	}
	return m, nil
}

// Call invokes a bound method. Stream parameters (func(T) error) are
// supplied by the caller as emit callbacks keyed by the parameter order among
// stream parameters; their JSON argument is ignored.
func (r *Registry) Call(ctx context.Context, name string, rawArgs []json.RawMessage, emit func(channel int, value any) error) (any, error) {
	m := r.methods[name]
	if m == nil {
		return nil, fmt.Errorf("未知方法：%s", name)
	}
	if len(rawArgs) != len(m.params) {
		return nil, fmt.Errorf("参数数量不匹配：%s 需要 %d 个参数", name, len(m.params))
	}
	if emit == nil {
		emit = func(int, any) error { return errors.New("该方法是流式方法，请使用流式接口调用") }
	}
	args := make([]reflect.Value, 0, len(m.params)+1)
	if m.hasCtx {
		args = append(args, reflect.ValueOf(ctx))
	}
	channelIdx := 0
	for i, pt := range m.params {
		if m.streams[i] {
			idx := channelIdx
			channelIdx++
			arg := reflect.MakeFunc(pt, func(in []reflect.Value) []reflect.Value {
				err := emit(idx, in[0].Interface())
				if err != nil {
					return []reflect.Value{reflect.ValueOf(err)}
				}
				return []reflect.Value{reflect.Zero(errType)}
			})
			args = append(args, arg)
			continue
		}
		raw := rawArgs[i]
		if len(raw) == 0 || string(raw) == "null" {
			args = append(args, reflect.Zero(pt))
			continue
		}
		ptr := reflect.New(pt)
		if err := json.Unmarshal(raw, ptr.Interface()); err != nil {
			return nil, fmt.Errorf("参数 %d 解析失败：%w", i+1, err)
		}
		args = append(args, ptr.Elem())
	}

	var out []reflect.Value
	var panicErr error
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				panicErr = fmt.Errorf("方法执行异常：%v", rec)
			}
		}()
		out = m.fn.Call(args)
	}()
	if panicErr != nil {
		return nil, panicErr
	}
	switch len(out) {
	case 0:
		return nil, nil
	case 1:
		if m.resultIsErr {
			if !out[0].IsNil() {
				return nil, out[0].Interface().(error)
			}
			return nil, nil
		}
		if !m.hasResult {
			return nil, nil
		}
		return out[0].Interface(), nil
	case 2:
		if !out[1].IsNil() {
			return nil, out[1].Interface().(error)
		}
		return out[0].Interface(), nil
	}
	return nil, nil
}
