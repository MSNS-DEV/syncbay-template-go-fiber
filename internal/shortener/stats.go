package shortener

import (
	"fmt"
	"time"
)

// StatsDays is the length of the daily click series.
const StatsDays = 14

// DayCount is the number of clicks on one UTC day.
type DayCount struct {
	Day   time.Time // midnight UTC
	Count int64
}

// FillDays turns sparse per-day counts (keyed by UTC midnight) into a dense series of `days`
// entries ending with the UTC day of `now`, oldest first. Missing days count zero; counts outside
// the window are ignored.
func FillDays(counts map[time.Time]int64, now time.Time, days int) []DayCount {
	end := truncateDay(now)
	out := make([]DayCount, days)
	for i := 0; i < days; i++ {
		d := end.AddDate(0, 0, i-days+1)
		out[i] = DayCount{Day: d, Count: counts[d]}
	}
	return out
}

func truncateDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Bar is one bar of the stats chart, in SVG user units.
type Bar struct {
	X, Y, W, H float64
	Count      int64
	Label      string // short date, e.g. "Mar 4"
	Title      string // accessible description, e.g. "Mar 4: 3 clicks"
	ShowLabel  bool
}

// Chart is a ready-to-render bar chart.
type Chart struct {
	Width, Height, PlotHeight float64
	Bars                      []Bar
	Max                       int64
	Total                     int64
}

// BuildChart lays out a bar chart for a daily series. Heights scale to the largest day; a day
// with clicks is never drawn shorter than 2 units so it stays visible.
func BuildChart(series []DayCount, width, height float64) Chart {
	const labelSpace, gap = 18.0, 4.0
	c := Chart{Width: width, Height: height, PlotHeight: height - labelSpace}
	for _, d := range series {
		c.Total += d.Count
		if d.Count > c.Max {
			c.Max = d.Count
		}
	}
	if len(series) == 0 {
		return c
	}
	slot := width / float64(len(series))
	for i, d := range series {
		h := 0.0
		if c.Max > 0 {
			h = float64(d.Count) / float64(c.Max) * (c.PlotHeight - 4)
			if d.Count > 0 && h < 2 {
				h = 2
			}
		}
		noun := "clicks"
		if d.Count == 1 {
			noun = "click"
		}
		label := d.Day.Format("Jan 2")
		c.Bars = append(c.Bars, Bar{
			X: float64(i)*slot + gap/2, W: slot - gap, Y: c.PlotHeight - h, H: h,
			Count: d.Count, Label: label, Title: fmt.Sprintf("%s: %d %s", label, d.Count, noun),
			ShowLabel: (len(series)-1-i)%2 == 0,
		})
	}
	return c
}
