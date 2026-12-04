package tunnel

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/metacubex/mihomo/component/process"
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
)

type routeTarget struct {
	proxy       string
	provider    *string // nil 表示配置中的全局节点。
	ipwoSession string
}

type pidRoute struct {
	startTime uint64
	routeTarget
}

type sourceRoute struct {
	routeTarget
}

type pidRouteMatch struct {
	pid         int32
	route       pidRoute
	destination netip.AddrPort
}

type sourceRouteMatch struct {
	source netip.Addr
	route  sourceRoute
}

const pidRouteCleanupInterval = 30 * time.Second

// PID/source 绑定和清理定时器与代理节点、订阅表共用 configMux。
var (
	pidRoutes       = make(map[int32]pidRoute)
	sourceRoutes    = make(map[netip.Addr]sourceRoute)
	pidRouteCleanup *time.Timer
)

// SetPIDRoute 将当前进程绑定到具体节点，重复设置同一 PID 时覆盖旧绑定。
func SetPIDRoute(pid int32, name string) error {
	startTime, err := process.PIDStartTime(pid)
	if err != nil {
		return fmt.Errorf("cannot read process %d: %w", pid, err)
	}
	configMux.Lock()
	defer configMux.Unlock()
	provider, ok := pidRouteProvider(name)
	if !ok {
		return fmt.Errorf("expected a unique proxy node, got %q", name)
	}
	pidRoutes[pid] = pidRoute{
		startTime:   startTime,
		routeTarget: routeTarget{proxy: name, provider: provider},
	}
	if pidRouteCleanup == nil {
		pidRouteCleanup = time.AfterFunc(pidRouteCleanupInterval, prunePIDRoutes)
	}
	return nil
}

// DeletePIDRoute 删除绑定。已建立的 TCP 连接继续使用原来的出站。
func DeletePIDRoute(pid int32) {
	configMux.Lock()
	defer configMux.Unlock()
	delete(pidRoutes, pid)
}

// SetSourceRoute 将 TUN 来源 IP 绑定到具体节点，重复设置时覆盖旧绑定和会话。
func SetSourceRoute(source netip.Addr, name string) error {
	if !source.IsValid() {
		return errors.New("invalid source IP")
	}
	source = source.Unmap()
	configMux.Lock()
	defer configMux.Unlock()
	provider, ok := pidRouteProvider(name)
	if !ok {
		return fmt.Errorf("expected a unique proxy node, got %q", name)
	}
	sourceRoutes[source] = sourceRoute{
		routeTarget: routeTarget{proxy: name, provider: provider},
	}
	return nil
}

// DeleteSourceRoute 删除来源 IP 绑定。已建立的连接继续使用原来的出站。
func DeleteSourceRoute(source netip.Addr) {
	configMux.Lock()
	defer configMux.Unlock()
	delete(sourceRoutes, source.Unmap())
}

// SetPIDRouteIPWO sets the session for new connections on an existing PID route.
func SetPIDRouteIPWO(pid int32, sid string, minutes int) error {
	if len(sid) != 8 || strings.Trim(sid, "0123456789") != "" {
		return errors.New("IPWO sid must be an 8-digit string")
	}
	if minutes < 1 || minutes > 180 {
		return errors.New("IPWO time must be between 1 and 180 minutes")
	}
	configMux.Lock()
	defer configMux.Unlock()
	route, ok := pidRoutes[pid]
	if !ok {
		return fmt.Errorf("PID %d has no proxy binding", pid)
	}
	start, err := process.PIDStartTime(pid)
	if err != nil || start != route.startTime {
		return fmt.Errorf("PID %d no longer matches its proxy binding", pid)
	}
	proxy := route.currentProxy()
	if proxy == nil {
		return fmt.Errorf("proxy node %q for PID %d is unavailable", route.proxy, pid)
	}
	session := fmt.Sprintf("_sid_%s_time_%d", sid, minutes)
	if _, err := withPIDRouteIPWOSession(proxy, session); err != nil {
		return err
	}
	route.ipwoSession = session
	pidRoutes[pid] = route
	return nil
}

// SetSourceRouteIPWO sets the session for new connections on a source-IP route.
func SetSourceRouteIPWO(source netip.Addr, sid string, minutes int) error {
	if len(sid) != 8 || strings.Trim(sid, "0123456789") != "" {
		return errors.New("IPWO sid must be an 8-digit string")
	}
	if minutes < 1 || minutes > 180 {
		return errors.New("IPWO time must be between 1 and 180 minutes")
	}
	source = source.Unmap()
	configMux.Lock()
	defer configMux.Unlock()
	route, ok := sourceRoutes[source]
	if !ok {
		return fmt.Errorf("source %s has no proxy binding", source)
	}
	proxy := route.currentProxy()
	if proxy == nil {
		return fmt.Errorf("proxy node %q for source %s is unavailable", route.proxy, source)
	}
	session := fmt.Sprintf("_sid_%s_time_%d", sid, minutes)
	if _, err := withPIDRouteIPWOSession(proxy, session); err != nil {
		return err
	}
	route.ipwoSession = session
	sourceRoutes[source] = route
	return nil
}

func withPIDRouteIPWOSession(proxy C.Proxy, session string) (C.Proxy, error) {
	node, ok := proxy.(interface {
		WithIPWOSession(string) (C.Proxy, error)
	})
	if !ok {
		return nil, errors.New("proxy node does not support IPWO sessions")
	}
	return node.WithIPWOSession(session)
}

func prunePIDRoutes() {
	configMux.Lock()
	defer configMux.Unlock()
	for pid, route := range pidRoutes {
		start, err := process.PIDStartTime(pid)
		// 只清理已确认退出或被复用的 PID，保留暂时无法查询的绑定。
		if errors.Is(err, syscall.ESRCH) || (err == nil && start != route.startTime) {
			delete(pidRoutes, pid)
		}
	}
	if len(pidRoutes) == 0 {
		pidRouteCleanup = nil
		return
	}
	pidRouteCleanup.Reset(pidRouteCleanupInterval)
}

// pidRouteProvider 在登记时确定节点来源。调用时须持有 configMux。
func pidRouteProvider(name string) (*string, bool) {
	if proxy := proxies[name]; proxy != nil {
		// 适配器类型枚举中，内置动作和策略组排在具体代理协议之前。
		return nil, proxy.Type() >= C.Shadowsocks
	}
	var match *string
	for providerName, provider := range providers {
		proxy, ambiguous := pidProviderProxy(provider, name)
		if ambiguous || (proxy != nil && match != nil) {
			return nil, false
		}
		if proxy != nil {
			source := providerName
			match = &source
		}
	}
	return match, match != nil
}

func pidProviderProxy(provider P.ProxyProvider, name string) (C.Proxy, bool) {
	if provider == nil {
		return nil, false
	}
	var match C.Proxy
	for _, proxy := range provider.Proxies() {
		if proxy.Name() == name && proxy.Type() >= C.Shadowsocks {
			if match != nil {
				return nil, true
			}
			match = proxy
		}
	}
	return match, false
}

func matchPIDRoute(metadata *C.Metadata) (pidRouteMatch, error) {
	if metadata.Type != C.TUN || metadata.SpecialProxy != "" || mode == Direct || mode == Global {
		return pidRouteMatch{}, nil
	}
	configMux.RLock()
	defer configMux.RUnlock()
	if len(pidRoutes) == 0 {
		return pidRouteMatch{}, nil
	}
	source := netip.AddrPortFrom(metadata.SrcIP, metadata.SrcPort)
	destination := metadata.AddrPort()
	// DNS 映射和嗅探可能会改写拨号目标，比较套接字时优先使用 TUN 收到的原始目的地址。
	if raw, ok := metadata.RawDstAddr.(interface{ AddrPort() netip.AddrPort }); ok {
		destination = raw.AddrPort()
	}
	if !source.IsValid() || !destination.IsValid() {
		return pidRouteMatch{}, nil
	}

	var matched pidRouteMatch
	for pid, route := range pidRoutes {
		if !process.PIDOwnsSocket(pid, metadata.NetWork, source, destination) {
			continue
		}
		// 确认连接归属后再核对启动时间，避免新进程复用旧 PID 时继承绑定。
		if start, err := process.PIDStartTime(pid); err != nil || start != route.startTime {
			continue
		}
		if matched.pid != 0 {
			return pidRouteMatch{}, fmt.Errorf("ambiguous PID route for %s", source)
		}
		matched = pidRouteMatch{pid: pid, route: route, destination: destination}
	}
	return matched, nil
}

func matchSourceRoute(metadata *C.Metadata) sourceRouteMatch {
	if metadata.Type != C.TUN || metadata.SpecialProxy != "" || mode == Direct || mode == Global {
		return sourceRouteMatch{}
	}
	source := metadata.SrcIP.Unmap()
	if !source.IsValid() {
		return sourceRouteMatch{}
	}
	configMux.RLock()
	defer configMux.RUnlock()
	route, ok := sourceRoutes[source]
	if !ok {
		return sourceRouteMatch{}
	}
	return sourceRouteMatch{source: source, route: route}
}

// 只在绑定时选定的来源中查找当前节点。调用时须持有 configMux。
func (route routeTarget) currentProxy() C.Proxy {
	if route.provider != nil {
		proxy, _ := pidProviderProxy(providers[*route.provider], route.proxy)
		return proxy
	}
	if proxy := proxies[route.proxy]; proxy != nil && proxy.Type() >= C.Shadowsocks {
		return proxy
	}
	return nil
}

func (route routeTarget) resolve(metadata *C.Metadata, helper C.RuleMatchHelper) (C.Proxy, C.Rule, error) {
	configMux.RLock()
	defer configMux.RUnlock()
	if !slices.ContainsFunc(pidRules, func(rule C.Rule) bool {
		return rule.Adapter() == route.proxy
	}) {
		proxy, err := route.outbound(metadata.NetWork)
		return proxy, nil, err
	}
	for _, rule := range pidRules {
		target := rule.Adapter()
		if target != route.proxy && target != "DIRECT" {
			continue
		}
		if ok, _ := rule.Match(metadata, helper); !ok {
			continue
		}
		if target == "DIRECT" {
			return proxies["DIRECT"], rule, nil
		}
		proxy, err := route.outbound(metadata.NetWork)
		return proxy, rule, err
	}
	return proxies["DIRECT"], nil, nil
}

func (matched pidRouteMatch) resolve(metadata *C.Metadata, helper C.RuleMatchHelper) (C.Proxy, C.Rule, error) {
	return matched.route.routeTarget.resolve(metadata, helper)
}

func (matched sourceRouteMatch) resolve(metadata *C.Metadata, helper C.RuleMatchHelper) (C.Proxy, C.Rule, error) {
	return matched.route.routeTarget.resolve(metadata, helper)
}

// outbound resolves the node while configMux is held.
func (route routeTarget) outbound(network C.NetWork) (C.Proxy, error) {
	proxy := route.currentProxy()
	if proxy == nil {
		return nil, fmt.Errorf("proxy node %q is unavailable", route.proxy)
	}
	if network == C.UDP && !proxy.SupportUDP() {
		return nil, fmt.Errorf("proxy node %q does not support UDP", route.proxy)
	}
	if session := route.ipwoSession; session != "" {
		return withPIDRouteIPWOSession(proxy, session)
	}
	return proxy, nil
}
