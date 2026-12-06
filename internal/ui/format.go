package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

var months = [...]string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// listTime is the compact time in the chat list: 14:05, Dün, Pzt, 02.12.26.
func listTime(ts int64) string {
	if ts == 0 {
		return ""
	}
	t, now := time.Unix(ts, 0), time.Now()
	switch {
	case sameDay(t, now):
		return t.Format("15:04")
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "Dün"
	case now.Sub(t) < 6*24*time.Hour:
		return [...]string{"Paz", "Pzt", "Sal", "Çar", "Per", "Cum", "Cmt"}[t.Weekday()]
	default:
		return t.Format("02.01.06")
	}
}

// dayLabel is the date separator text: Bugün, Dün, 2 Aralık, 2 Aralık 2025.
func dayLabel(t time.Time) string {
	now := time.Now()
	switch {
	case sameDay(t, now):
		return "Bugün"
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "Dün"
	case t.Year() == now.Year():
		return strconv.Itoa(t.Day()) + " " + months[t.Month()-1]
	default:
		return strconv.Itoa(t.Day()) + " " + months[t.Month()-1] + " " + strconv.Itoa(t.Year())
	}
}

func lastSeen(t time.Time) string {
	now := time.Now()
	switch {
	case sameDay(t, now):
		return "bugün " + t.Format("15:04")
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "dün " + t.Format("15:04")
	}
	return t.Format("02.01 15:04")
}

func humanSize(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	case n < 1<<30:
		return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(1<<20)), ".", ",", 1)
	}
	return strings.Replace(fmt.Sprintf("%.1f GB", float64(n)/(1<<30)), ".", ",", 1)
}
