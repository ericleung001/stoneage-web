package main

import (
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// events 预设：时区 Asia/Hong_Kong、清单空（没有活动，基础倍率维持原版 1 倍）。
func TestEventsDefault(t *testing.T) {
	cfg := defaultConfig()
	defs, loc, err := cfg.Events.world()
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 0 || loc.String() != "Asia/Hong_Kong" {
		t.Errorf("预设 events = %v, %v", defs, loc)
	}
	if cfg.Rules.ExpRate != 1 || cfg.Rules.DropRate != 1 {
		t.Errorf("基础倍率预设应为 1：exp=%v drop=%v", cfg.Rules.ExpRate, cfg.Rules.DropRate)
	}
}

func TestEventsParse(t *testing.T) {
	cfg := defaultConfig()
	err := yaml.Unmarshal([]byte(`
events:
  list:
    - id: weekend-exp
      name: 周末经验加倍
      days: [sat, sun]
      start: "20:00"
      end: "22:00"
      expMult: 2
      dropMult: 1.5
    - id: night-owl
      name: 夜猫子
      start: "23:00"
      end: "01:00"
      expMult: 1.5
`), &cfg)
	if err != nil {
		t.Fatal(err)
	}
	defs, loc, err := cfg.Events.world()
	if err != nil {
		t.Fatal(err)
	}
	// config.local 只写 list 时，时区保留预设 Asia/Hong_Kong
	if loc.String() != "Asia/Hong_Kong" || len(defs) != 2 {
		t.Fatalf("defs=%+v loc=%v", defs, loc)
	}
	d := defs[0]
	if d.ID != "weekend-exp" || d.StartMin != 1200 || d.EndMin != 1320 || d.ExpMult != 2 || d.DropMult != 1.5 ||
		len(d.Days) != 2 || d.Days[0] != time.Saturday || d.Days[1] != time.Sunday {
		t.Errorf("weekend-exp 解析不对：%+v", d)
	}
	if defs[1].EndMin != 60 || len(defs[1].Days) != 0 {
		t.Errorf("night-owl 应为每天跨夜：%+v", defs[1])
	}
}

func TestEventsInvalid(t *testing.T) {
	for _, y := range []string{
		"events:\n  timezone: Mars/Olympus\n",
		"events:\n  list:\n    - {id: 'Bad ID', name: x, start: '20:00', end: '22:00'}\n",
		"events:\n  list:\n    - {id: a, name: x, start: '8pm', end: '22:00'}\n",
		"events:\n  list:\n    - {id: a, name: x, start: '24:00', end: '22:00'}\n",
		"events:\n  list:\n    - {id: a, name: x, days: [funday], start: '20:00', end: '22:00'}\n",
		"events:\n  list:\n    - {id: a, name: x, start: '20:00', end: '20:00'}\n",
		"events:\n  list:\n    - {id: a, name: x, start: '20:00', end: '22:00', expMult: -2}\n",
		"events:\n  list:\n    - {id: a, name: x, start: '20:00', end: '22:00'}\n    - {id: a, name: y, start: '21:00', end: '23:00'}\n",
	} {
		cfg := defaultConfig()
		if err := yaml.Unmarshal([]byte(y), &cfg); err != nil {
			t.Fatalf("%q unmarshal: %v", y, err)
		}
		if _, _, err := cfg.Events.world(); err == nil {
			t.Errorf("设定 %q 应报错", y)
		}
	}
}
