// saserver：石器时代 H5 重制版的游戏服务端。
//
//	运行 bin/saserver.exe，设定在 h5/config.yaml（见 config.go），没有命令行参数。
//
// 同一个端口提供：/ws（游戏连接）、/（客户端页面）、/assets/（导出的美术与音频）。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/server"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

func main() {
	level := new(slog.LevelVar)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	cfg, cfgPath, err := loadConfig()
	if err != nil {
		log.Error("读取设定失败", "file", cfgPath, "err", err)
		os.Exit(1)
	}
	for _, w := range cfg.Warnings {
		log.Warn("设定", "msg", w)
	}
	if err := level.UnmarshalText([]byte(cfg.Log)); err != nil {
		log.Error("log 要是 debug / info / warn / error", "log", cfg.Log)
		os.Exit(1)
	}
	rules, _ := cfg.Rules.world() // loadConfig 检查过了
	bossCfg, _ := cfg.WorldBoss.world()
	arena, _ := cfg.PvpArena.world()
	log.Info("设定", "file", cfgPath, "addr", cfg.Addr, "gms", cfg.GMs, "maxChars", cfg.MaxChars, "rules", fmt.Sprintf("%+v", cfg.Rules))
	start := time.Now()
	game, err := data.Load(cfg.Data)
	if err != nil {
		log.Error("读取原版数据失败", "err", err)
		os.Exit(1)
	}
	log.Info("原版数据已加载", "floors", len(game.Floors), "tileAttrs", len(game.Tiles), "warnings", len(game.Warnings), "took", time.Since(start))

	db, err := store.OpenSQLite(cfg.DB)
	if err != nil {
		log.Error("打开数据库失败", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := world.MigrateExp(context.Background(), db, game, log); err != nil {
		log.Error("换算经验存档失败", "err", err)
		os.Exit(1)
	}

	// SIGINT（Ctrl-C）与 SIGTERM（systemd / Docker stop）都要走同一条优雅停机、存档的路
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 数据库自动备份：开机后不久先备一份（顺便验证备份路径可用），之后按间隔备，停机前再备一份
	backupDir, backupEvery, backupKeep := cfg.backupSettings()
	backupDone := make(chan struct{})
	if backupEvery > 0 {
		log.Info("数据库自动备份", "dir", backupDir, "every", backupEvery, "keep", backupKeep)
		go func() {
			defer close(backupDone)
			backup := func(why string) {
				bctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				if path, err := db.Backup(bctx, backupDir, backupKeep); err != nil {
					log.Error("数据库备份失败", "why", why, "err", err)
				} else {
					log.Info("数据库备份完成", "why", why, "file", path)
				}
			}
			select {
			case <-time.After(time.Minute):
				backup("开机")
			case <-ctx.Done():
				backup("停机前")
				return
			}
			tick := time.NewTicker(backupEvery)
			defer tick.Stop()
			for {
				select {
				case <-tick.C:
					backup("定时")
				case <-ctx.Done():
					backup("停机前")
					return
				}
			}
		}()
	} else {
		close(backupDone)
		log.Warn("数据库自动备份已停用（backupIntervalHours 为负数）")
	}

	// 限时活动：所有线路共用一份状态（排程由服务端时钟推导，GM 手动覆写存 kv，重启后读回）
	eventDefs, eventLoc, _ := cfg.Events.world() // loadConfig 检查过了
	events := world.NewEventManager(eventDefs, eventLoc, db, log)
	if len(eventDefs) > 0 {
		names := make([]string, len(eventDefs))
		for i, d := range eventDefs {
			names[i] = d.ID
		}
		log.Info("限时活动", "timezone", eventLoc.String(), "events", names)
	}

	// 移動／戰鬥速度：全部線共用管理器，GM /speed 逐線調節，存 kv 跨重啟；
	// 預設用 rules.walkSpeed / battleSpeed（預設 1.5）
	speeds := world.NewSpeedManager(db, log, rules.WalkSpeed, rules.BattleSpeed)

	// 線路開關：全部線共用管理器，GM /line 逐線開關，存 kv 跨重啟；
	// config enabledLines 只係初始狀態（唔寫 = 全部開啟）
	lineMgr := world.NewLineManager(db, log, cfg.EnabledLines)

	// 維護模式：全部線共用管理器，GM menu /maintenance 開關同改公告文字，存 kv 跨重啟；
	// 開啟時登入頁公告第一頁長顯示維護公告、非 GM 新登入被擋，GM 可入內測試
	maintMgr := world.NewMaintenanceManager(db, log)
	if st := maintMgr.State(); st.Enabled {
		log.Warn("維護模式開啟中（非 GM 唔入得，GM 可入內測試）", "text", st.Text)
	}

	// 每条线路一个独立的世界（原版每条线路是一台 gmsv），共用账号与角色存档
	var lines []*server.Line
	var wg sync.WaitGroup
	var families *world.Families // 家族是所有线路共用的（原版放在帐号服务器 AC）
	var boss *world.WorldBoss    // 世界 Boss 血量 / 參與 / 派獎全服共用一份（worldboss.go）
	gms := map[string]bool{}
	for _, a := range cfg.GMs {
		gms[strings.ToLower(strings.TrimSpace(a))] = true
	}
	for _, group := range cfg.Groups {
		gname := group.Name
		for _, n := range group.Lines {
			id := len(lines) + 1
			w := world.New(game, db, log.With("line", gname+n), int64(id))
			w.GMs = gms
			w.Rules = rules
			w.Boss = bossCfg
			w.Arena = arena
			w.Name = gname + n

			if families == nil {
				families = w.Families()
			}
			w.ShareFamilies(families)
			w.ShareEvents(events)
			if boss == nil {
				boss = w.WorldBossManager()
			}
			w.ShareWorldBoss(boss)
			speeds.Register(id, gname+n, w)
			lineMgr.Register(id, gname+n, w)
			maintMgr.Register(w)
			lines = append(lines, &server.Line{ID: id, Group: gname, Name: n, World: w})
			wg.Add(1)
			go func() { w.Run(ctx); wg.Done() }()
		}
	}
	lineMgr.Finalize()
	log.Info("线路已启动", "count", len(lines), "lines", lineMgr.StatusText())
	worldDone := make(chan struct{})
	go func() { wg.Wait(); close(worldDone) }()

	mux := http.NewServeMux()
	// GM 账号：还没注册的名字提醒一下（注册时会保留给管理员，别人注册不走）；对外监听时再提醒一次
	for name := range gms {
		if ok, err := db.AccountExists(ctx, name); err == nil && !ok {
			log.Warn("GM 账号还没注册（别人注册不了这个名字，请尽快自己注册）", "account", name)
		}
	}
	if !isLoopbackAddr(cfg.Addr) {
		if cfg.TLSCert == "" {
			// loadConfig 已经挡下没写 allowInsecure 的情况，能走到这里是管理员明确开的
			log.Warn("对外监听而且没有 TLS（allowInsecure）：账号密码会明文传输，确定前面有代理做 TLS", "addr", cfg.Addr)
		}
		if len(gms) > 0 {
			log.Warn("对外监听时请确认 GM 账号用的是强密码", "gms", cfg.GMs)
		}
	}
	trusted, err := server.ParseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		log.Error("trustedProxies 设定不对", "err", err)
		os.Exit(1)
	}
	mux.Handle("/ws", &server.Server{Lines: lines, Store: db, Log: log, Origins: cfg.Origins, MaxChars: cfg.MaxChars, GMs: gms,
		MaxConns: cfg.MaxConns, MaxConnsPerIP: cfg.MaxConnsPerIP, TrustedProxies: trusted,
		DisableRegistration: !cfg.AllowRegistration, Maintenance: maintMgr})

	mux.Handle("/assets/", gzipped(http.StripPrefix("/assets/", http.FileServer(noListing{http.Dir(cfg.Assets)}))))
	// 登入公告外置檔：每次請求即時讀 cfg.AnnounceFile，改檔唔使重啟/rebuild；檔唔存在回 404，client 用內置公告
	mux.Handle("/announce.json", announceHandler(cfg.AnnounceFile, maintMgr))
	// 客户端页面与脚本 no-store 完全唔快取：no-cache 仍可 304 沿用舊版，
	// 長開 tab／代理快取會令玩家用到舊 UI（例如賣出數量窗冇批量掣）；資源文件不变，交给浏览器缓存
	clientFiles := gzipped(http.FileServer(noListing{http.Dir(cfg.Client)}))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ct, cc, ok := staticIconHeaders(r.URL.Path); ok {
			// Favicon / PWA icon：內容由 build 生成、index 連結帶 ?v= 版本，容許瀏覽器快取；
			// 無版本嘅 /favicon.ico（瀏覽器自動請求）快取短啲，換 icon 時唔使等太耐。
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Cache-Control", cc)
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}
		clientFiles.ServeHTTP(w, r)
	}))

	srv := &http.Server{Addr: cfg.Addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	scheme := "http"
	if cfg.TLSCert != "" {
		scheme = "https"
	}
	if !cfg.AllowRegistration {
		log.Warn("新账号注册已关闭（allowRegistration: false），已有账号可照常登录")
	}
	log.Info("服务端已启动", "url", scheme+"://"+cfg.Addr+"/")
	if cfg.TLSCert != "" {
		err = srv.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {

		log.Error("监听失败", "err", err)
		os.Exit(1)
	}
	<-worldDone
	select {
	case <-backupDone: // 等停机前备份写完才退出
	case <-time.After(30 * time.Second):
		log.Warn("停机前备份超时，先退出")
	}
	log.Info("已退出，在线角色位置已保存")
}

// staticIconHeaders 回 favicon / PWA icon 同 manifest 嘅 Content-Type 與 Cache-Control。
// 其他 client 檔案唔入呢度，維持 no-store 唔快取。
func staticIconHeaders(path string) (contentType, cacheControl string, ok bool) {
	switch path {
	case "/favicon.ico":
		return "image/x-icon", "public, max-age=86400", true
	case "/favicon-16x16.png", "/favicon-32x32.png", "/favicon-48x48.png",
		"/apple-touch-icon.png", "/icon-192.png", "/icon-512.png":
		return "image/png", "public, max-age=604800, immutable", true
	case "/manifest.webmanifest":
		return "application/manifest+json", "public, max-age=86400", true
	}
	return "", "", false
}

// announceHandler 即時讀登入公告檔（唔快取內容）：管理員改檔後玩家重新整理登入頁即見新公告，
// 唔使重啟服務端。回應 no-store 防瀏覽器/代理快取舊版；檔唔存在或太大回 404，client 用內置公告。
// 維護模式開住時，維護公告即時注入做第一頁長顯示（GM menu 改字即時跟），直到重新開放先消失；
// 公告檔唔存在／格式唔啱都照出維護頁，唔俾維護公告被爛檔遮住。
func announceHandler(path string, maint *world.MaintenanceManager) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		b, err := os.ReadFile(path)
		if maint != nil {
			if st := maint.State(); st.Enabled {
				b = injectMaintenanceAnnounce(b, st.Text)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write(b)
				return
			}
		}
		if err != nil || len(b) > 256<<10 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	})
}

// injectMaintenanceAnnounce 把維護公告插做登入公告第一頁（pages 同 zh-Hant/zh-Hans 都插）。
func injectMaintenanceAnnounce(b []byte, text string) []byte {
	page := []any{"維護公告", []string{text, "維護期間暫停登入，管理員可入內測試；重新開放後本公告會自動消失。"}}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil || obj == nil {
		obj = map[string]any{}
	}
	keys := []string{}
	for _, k := range []string{"pages", "zh-Hant", "zh-Hans"} {
		if _, ok := obj[k]; ok {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		keys = []string{"pages"}
	}
	for _, k := range keys {
		pages, _ := obj[k].([]any)
		obj[k] = append([]any{page}, pages...)
	}
	out, err := json.Marshal(obj)
	if err != nil {
		out, _ = json.Marshal(map[string]any{"pages": []any{page}})
	}
	return out
}

// noListing 是不列目录的 http.FileSystem：打开到目录时只给 index.html，没有就 404（不把源码目录列给人看）。
type noListing struct{ fs http.FileSystem }

func (n noListing) Open(name string) (http.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		idx := strings.TrimSuffix(name, "/") + "/index.html"
		if _, err := n.fs.Open(idx); err != nil {
			f.Close()
			return nil, os.ErrNotExist
		}
	}
	return f, nil
}
