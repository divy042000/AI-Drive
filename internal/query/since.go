package query

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParseSince turns "7d", "24h" or "2026-01-31" into a unix time. "" gives 0.
func ParseSince(s string, now time.Time) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if strings.HasSuffix(s, "d") || strings.HasSuffix(s, "h") {
		n, err := strconv.Atoi(s[:len(s)-1])
		if err != nil || n < 0 {
			return 0, fmt.Errorf("bad 'since' value %q (use 7d, 24h or 2026-01-31)", s)
		}
		d := time.Duration(n) * time.Hour
		if strings.HasSuffix(s, "d") {
			d *= 24
		}
		return now.Add(-d).Unix(), nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		return 0, fmt.Errorf("bad 'since' value %q (use 7d, 24h or 2026-01-31)", s)
	}
	return t.Unix(), nil
}
