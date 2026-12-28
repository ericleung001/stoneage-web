package server

import (
	"net/http"
	"testing"
)

func TestConnLimiter(t *testing.T) {
	l := newConnLimiter(3, 2)
	if !l.acquire("1.1.1.1") || !l.acquire("1.1.1.1") {
		t.Fatal("上限内的连线应该放行")
	}
	if l.acquire("1.1.1.1") {
		t.Error("同一 IP 超过每 IP 上限应该拒绝")
	}
	if !l.acquire("2.2.2.2") {
		t.Fatal("别的 IP 应该放行")
	}
	if l.acquire("3.3.3.3") {
		t.Error("超过全域上限应该拒绝")
	}
	l.release("1.1.1.1")
	if !l.acquire("3.3.3.3") {
		t.Error("释放后应该有位")
	}
	l.release("9.9.9.9") // 没占过的 IP 释放不能把计数弄负
	if l.acquire("4.4.4.4") {
		t.Error("计数不应被多余的 release 弄乱")
	}
}

func TestConnLimiterDefaults(t *testing.T) {
	l := newConnLimiter(0, 0)
	if l.max != defaultMaxConns || l.maxPerIP != defaultMaxConnsPerIP {
		t.Errorf("0 应该用预设值：%d / %d", l.max, l.maxPerIP)
	}
}

func TestClientIP(t *testing.T) {
	trusted, err := ParseTrustedProxies([]string{"127.0.0.1", "172.17.0.0/16", "::1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseTrustedProxies([]string{"不是IP"}); err == nil {
		t.Error("写错的 trustedProxies 应该报错")
	}
	cases := []struct {
		remote, xff, want string
	}{
		{"203.0.113.9:1234", "", "203.0.113.9"},                       // 直连
		{"203.0.113.9:1234", "1.2.3.4", "203.0.113.9"},                // 对端不受信任：XFF 是伪造的，不看
		{"127.0.0.1:1234", "203.0.113.9", "203.0.113.9"},              // 本机代理转发的真 IP
		{"172.17.0.2:1234", "203.0.113.9, 172.17.0.5", "203.0.113.9"}, // 跳过受信任的代理链
		{"127.0.0.1:1234", "1.2.3.4, 203.0.113.9", "203.0.113.9"},     // 玩家伪造的最左边不算，取代理看到的那个
		{"127.0.0.1:1234", "127.0.0.1", "127.0.0.1"},                  // 全是受信任代理时取最左边
		{"127.0.0.1:1234", "怪东西", "127.0.0.1"},                        // 头里有无效值就整条不信
		{"127.0.0.1:1234", "", "127.0.0.1"},                           // 代理没带 XFF
		{"[2001:db8::1]:1234", "1.2.3.4", "2001:db8::1"},              // IPv6 直连
		{"[::1]:1234", "2001:db8::2", "2001:db8::2"},                  // IPv6 代理
		{"[::ffff:203.0.113.9]:1234", "", "203.0.113.9"},              // IPv4-mapped 正规化
	}
	for _, c := range cases {
		r := &http.Request{RemoteAddr: c.remote, Header: http.Header{}}
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := clientIP(r, trusted); got != c.want {
			t.Errorf("remote=%s xff=%q：得到 %s，想要 %s", c.remote, c.xff, got, c.want)
		}
	}
	// 没设定 trustedProxies 时永远用对端 IP
	r := &http.Request{RemoteAddr: "127.0.0.1:1234", Header: http.Header{"X-Forwarded-For": {"203.0.113.9"}}}
	if got := clientIP(r, nil); got != "127.0.0.1" {
		t.Errorf("没设定 trustedProxies 不应看 XFF：%s", got)
	}
}
