package server

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"sync"
)

// 连线上限的预设（config.yaml 的 maxConns / maxConnsPerIP 没写或写 0 时用）。
// 每 IP 给得宽一点：宿舍、公司、行动网络 CGNAT 后面可以有很多真玩家共用一个 IP。
const (
	defaultMaxConns      = 2000
	defaultMaxConnsPerIP = 50
)

// connLimiter 数同时连着的 WebSocket（还没登录的也算，握手前就占位），超过上限直接拒绝。
type connLimiter struct {
	mu       sync.Mutex
	max      int
	maxPerIP int
	total    int
	perIP    map[string]int
}

func newConnLimiter(max, maxPerIP int) *connLimiter {
	if max <= 0 {
		max = defaultMaxConns
	}
	if maxPerIP <= 0 {
		maxPerIP = defaultMaxConnsPerIP
	}
	return &connLimiter{max: max, maxPerIP: maxPerIP, perIP: map[string]int{}}
}

func (l *connLimiter) acquire(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= l.max || l.perIP[ip] >= l.maxPerIP {
		return false
	}
	l.total++
	l.perIP[ip]++
	return true
}

func (l *connLimiter) release(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.perIP[ip] == 0 {
		return // 没占过位的不扣，免得计数被弄负
	}
	l.total--
	if l.perIP[ip] == 1 {
		delete(l.perIP, ip)
	} else {
		l.perIP[ip]--
	}
}

// ParseTrustedProxies 把 config.yaml 的 trustedProxies（IP 或 CIDR）解析成网段清单。
func ParseTrustedProxies(list []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
			continue
		}
		return nil, fmt.Errorf("trustedProxies 的 %q 不是 IP 或 CIDR", s)
	}
	return out, nil
}

func isTrustedProxy(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// clientIP 是限速与连线上限用的来源 IP。
// 只有直接连进来的对端在 trustedProxies 里（自己架的 Caddy / Nginx / Cloudflare 回源等），
// 才看 X-Forwarded-For；从最右边往左跳过受信任的代理，第一个不受信任的就是玩家。
// 对端不受信任时完全不看这个头，不然任何人都能伪造 IP 绕过限速。
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return remoteIP(r.RemoteAddr)
	}
	ip := remote.Addr().Unmap()
	if len(trusted) == 0 || !isTrustedProxy(ip, trusted) {
		return ip.String()
	}
	var chain []netip.Addr
	for _, part := range strings.Split(r.Header.Get("X-Forwarded-For"), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		a, err := netip.ParseAddr(part)
		if err != nil {
			return ip.String() // 头里有怪东西就整条不信
		}
		chain = append(chain, a.Unmap())
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if !isTrustedProxy(chain[i], trusted) {
			return chain[i].String()
		}
	}
	if len(chain) > 0 {
		return chain[0].String()
	}
	return ip.String()
}
