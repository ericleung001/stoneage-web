// Package reserved 是防冒充管理員的保留名檢查：新註冊帳號、創角、寵物改名、
// 成立家族的名字都不准用 admin / gm / 管理員之類的名字，免得玩家冒充官方。
// 既有帳號與角色不受影響（只擋新建/改名，登入不查），config 的 gms 名單
// 另有保留邏輯（見 server.handleAuth）。
//
// 規則（client/src/reserved.ts 同步實作，改一邊要改另一邊）：
//   - 正規化：全形 ASCII 轉半形、轉小寫、去掉分隔符（_ - . 空白），
//     所以 Admin、ａｄｍｉｎ、a_d_m_i_n 都當 admin。
//   - 子字串封鎖：admin、administrator、gamemaster、管理員、管理员
//     （含「系統管理員」「遊戲管理員」等組合）。
//   - gm 只封 token 形式，避免誤傷含 gm 的普通名字（如 agm、gmx、magicgm）：
//     正規化後等於 gm、分隔符切出的 token 等於 gm、gm 加數字（gm01、01gm）、
//     gm 貼住中文字（gm石器、石器gm）。
package reserved

import "strings"

// substrings 是正規化後只要包含就封鎖的詞（可擴充）。
var substrings = []string{"administrator", "gamemaster", "admin", "管理員", "管理员"}

// normalize：全形轉半形、轉小寫。分隔符保留，gm token 檢查要用。
func normalize(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'Ａ' && r <= 'Ｚ':
			r = r - 'Ａ' + 'a'
		case r >= 'ａ' && r <= 'ｚ':
			r = r - 'ａ' + 'a'
		case r >= '０' && r <= '９':
			r = r - '０' + '0'
		case r == '＿':
			r = '_'
		case r >= 'A' && r <= 'Z':
			r = r - 'A' + 'a'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isSep(r rune) bool         { return r == '_' || r == '-' || r == '.' || r == ' ' || r == '　' }
func isDigit(r rune) bool       { return r >= '0' && r <= '9' }
func isASCIILetter(r rune) bool { return r >= 'a' && r <= 'z' }

// gmToken 檢查正規化名字裡有沒有獨立的 gm token。
func gmToken(norm string) bool {
	// 去掉分隔符後等於 gm（g_m、_gm_ 等）
	stripped := strings.Map(func(r rune) rune {
		if isSep(r) {
			return -1
		}
		return r
	}, norm)
	if stripped == "gm" {
		return true
	}
	// 分隔符切 token：gm、gm01、01gm
	for _, tok := range strings.FieldsFunc(norm, isSep) {
		if tok == "gm" {
			return true
		}
		if rest, ok := strings.CutPrefix(tok, "gm"); ok && rest != "" && allDigits(rest) {
			return true
		}
		if rest, ok := strings.CutSuffix(tok, "gm"); ok && rest != "" && allDigits(rest) {
			return true
		}
	}
	// gm 貼住非 ASCII 字母（中文字）：gm石器、石器gm、石器gm01
	runes := []rune(stripped)
	for i := 0; i+1 < len(runes); i++ {
		if runes[i] != 'g' || runes[i+1] != 'm' {
			continue
		}
		beforeOK := i == 0 || !isASCIILetter(runes[i-1])
		after := i + 2
		afterOK := after >= len(runes) || !isASCIILetter(runes[after])
		if beforeOK && afterOK {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	for _, r := range s {
		if !isDigit(r) {
			return false
		}
	}
	return len(s) > 0
}

// IsReserved 回報名字是否保留名（新建/改名時封鎖）。
func IsReserved(name string) bool {
	norm := normalize(name)
	if norm == "" {
		return false
	}
	stripped := strings.Map(func(r rune) rune {
		if isSep(r) {
			return -1
		}
		return r
	}, norm)
	for _, w := range substrings {
		if strings.Contains(stripped, w) {
			return true
		}
	}
	return gmToken(norm)
}

// Message 是封鎖時回給玩家的訊息（簡體原文，client i18n 會轉繁）。
const Message = "这个名字保留给管理员，请换一个名字"
