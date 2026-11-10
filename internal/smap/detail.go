package smap

import "strings"

const (
	detailCycle      = "cycle"
	detailUnverified = "unverified"
	detailOpen       = "open"
	detailScope      = "scope"
	detailJoin       = "join"
	detailGateway    = "gateway"
	detailMirror     = "mirror"
	detailStore      = "store"
	detailAccess     = "access"
)

func reservedDetail(key string) bool {
	switch key {
	case detailCycle, detailUnverified, detailOpen, detailScope, detailJoin, detailGateway, detailMirror, detailStore, detailAccess:
		return true
	}
	return false
}

// detailKey accepts only exact lowercase reserved keys, without a space before ':'.
func detailKey(line string) (key, value string, ok bool) {
	key, value, ok = strings.Cut(line, ":")
	return key, strings.TrimSpace(value), ok && reservedDetail(key)
}
