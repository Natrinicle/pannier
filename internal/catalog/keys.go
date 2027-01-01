package catalog

import (
	"strconv"
	"strings"
	"time"
)

func IsCatalogKey(key string) bool {
	return strings.HasPrefix(key, RelPrefix)
}

func ObjectKey(kind string, t time.Time, existing []string) string {
	utc := t.UTC().Format("20060102T150405Z")
	have := make(map[string]struct{}, len(existing))
	for _, k := range existing {
		have[k] = struct{}{}
	}
	base := RelPrefix + utc + "-" + kind + ".json"
	if _, ok := have[base]; !ok {
		return base
	}
	for n := 2; ; n++ {
		k := RelPrefix + utc + "-" + strconv.Itoa(n) + "-" + kind + ".json"
		if _, ok := have[k]; !ok {
			return k
		}
	}
}

func Newest(keys []string, which string) string {
	var best string
	var bestUTC string
	bestN := -1
	suffix := "-" + which + ".json"
	for _, k := range keys {
		if !strings.HasPrefix(k, RelPrefix) || !strings.HasSuffix(k, suffix) {
			continue
		}
		mid := strings.TrimPrefix(k, RelPrefix)
		mid = strings.TrimSuffix(mid, suffix)
		utc, n, ok := parseStamp(mid)
		if !ok {
			continue
		}
		if utc > bestUTC || (utc == bestUTC && n >= bestN) {
			bestUTC = utc
			bestN = n
			best = k
		}
	}
	return best
}

func parseStamp(mid string) (utc string, n int, ok bool) {
	// YYYYMMDDTHHMMSSZ or YYYYMMDDTHHMMSSZ-N
	const stamp = "20060102T150405Z"
	if len(mid) < len(stamp) {
		return "", 0, false
	}
	utc = mid[:len(stamp)]
	if _, err := time.Parse("20060102T150405Z", utc); err != nil {
		return "", 0, false
	}
	rest := mid[len(stamp):]
	if rest == "" {
		return utc, 1, true
	}
	if !strings.HasPrefix(rest, "-") {
		return "", 0, false
	}
	n, err := strconv.Atoi(rest[1:])
	if err != nil || n < 1 {
		return "", 0, false
	}
	return utc, n, true
}
