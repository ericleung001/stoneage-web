package world

import (
	"sort"
	"strings"
)

// 繁簡正規化：gamedata 暗號／關鍵字／答案係簡體，繁體介面玩家會打繁體。
// 比對前將繁體轉返簡體，繁簡都接受；同時將簡體預期值轉繁體比對，
// 處理詞彙覆寫一簡多寫法（例如账号／帐号都顯示帳號）。

var zhTradToSimpChar = map[rune]rune{}
var zhSimpToTradChar = map[rune]rune{}
var zhTradPhrases [][2]string // 繁 -> 簡，長詞優先
var zhSimpPhrases [][2]string // 簡 -> 繁，長詞優先

func init() {
	r := []rune(zhCharPairs)
	for i := 0; i+1 < len(r); i += 2 {
		if _, ok := zhSimpToTradChar[r[i]]; !ok {
			zhSimpToTradChar[r[i]] = r[i+1]
		}
		if _, ok := zhTradToSimpChar[r[i+1]]; !ok {
			zhTradToSimpChar[r[i+1]] = r[i]
		}
	}
	seenT := map[string]bool{}
	seenS := map[string]bool{}
	for _, p := range zhPhrases {
		if p[0] == p[1] {
			continue
		}
		if !seenT[p[1]] {
			seenT[p[1]] = true
			zhTradPhrases = append(zhTradPhrases, [2]string{p[1], p[0]})
		}
		if !seenS[p[0]] {
			seenS[p[0]] = true
			zhSimpPhrases = append(zhSimpPhrases, p)
		}
	}
	sort.Slice(zhTradPhrases, func(i, j int) bool { return len([]rune(zhTradPhrases[i][0])) > len([]rune(zhTradPhrases[j][0])) })
	sort.Slice(zhSimpPhrases, func(i, j int) bool { return len([]rune(zhSimpPhrases[i][0])) > len([]rune(zhSimpPhrases[j][0])) })
}

func zhConvert(s string, phrases [][2]string, chars map[rune]rune) string {
	for _, p := range phrases {
		if strings.Contains(s, p[0]) {
			s = strings.ReplaceAll(s, p[0], p[1])
		}
	}
	return strings.Map(func(r rune) rune {
		if v, ok := chars[r]; ok {
			return v
		}
		return r
	}, s)
}

// zhToSimp 將繁體轉簡體（已係簡體原樣）。
func zhToSimp(s string) string { return zhConvert(s, zhTradPhrases, zhTradToSimpChar) }

// zhToTrad 將簡體轉繁體（同 client 顯示轉換一致）。
func zhToTrad(s string) string { return zhConvert(s, zhSimpPhrases, zhSimpToTradChar) }

// zhEqual 繁簡等值：任一方向轉換後相同即成立。
func zhEqual(a, b string) bool {
	return a == b || zhToSimp(a) == zhToSimp(b) || zhToTrad(a) == zhToTrad(b)
}

// zhContains 繁簡包含：haystack 含 needle（任一繁簡寫法）。
func zhContains(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	return strings.Contains(haystack, needle) ||
		strings.Contains(zhToSimp(haystack), zhToSimp(needle)) ||
		strings.Contains(zhToTrad(haystack), zhToTrad(needle))
}
