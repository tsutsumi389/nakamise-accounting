package domain

import (
	"errors"
	"time"
)

var ErrInvalidMonth = errors.New("月は 2026-12 の形で指定してください")

// JST は日本時間。月の区切りと帳簿の日付に使う。
var JST = time.FixedZone("JST", 9*60*60)

// Month は、2026-12 の形の月の始まりと終わりを日本時間で返す。
func Month(s string) (from, to time.Time, err error) {
	from, err = time.ParseInLocation("2006-01", s, JST)
	if err != nil {
		return from, to, ErrInvalidMonth
	}
	return from, from.AddDate(0, 1, 0), nil
}
