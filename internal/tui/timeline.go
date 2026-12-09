package tui

import (
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/joegoldin/audiomemo/internal/transcribe"
)

const (
	previewGap      = 5 * time.Second
	previewInterval = 30 * time.Second
)

var sideLabels = [2]string{"Us", "Them"}

type sideTimeline struct {
	committed [2][]transcribe.TimedPreviewText
	drafts    [2]transcribe.TimedPreviewText
	levels    [2]float64
	markers   []timelineMarker
}

type timelineMarker struct {
	at  time.Time
	row int
}

func (t *sideTimeline) consumed() [2]int {
	return [2]int{len(t.committed[0]), len(t.committed[1])}
}

func (t *sideTimeline) update(updates [2]transcribe.SidePreviewUpdate) bool {
	changed := false
	for i, u := range updates {
		if len(u.Committed) > 0 || t.drafts[i] != u.Draft {
			t.committed[i] = append(t.committed[i], u.Committed...)
			t.drafts[i] = u.Draft
			changed = true
		}
		t.levels[i] = u.Level
	}
	return changed
}

type timelineSection struct {
	at        time.Time
	committed [2][]string
	drafts    [2]string
}

func (t *sideTimeline) sections() []timelineSection {
	type entry struct {
		transcribe.TimedPreviewText
		lane  int
		draft bool
	}
	var entries []entry
	for i, text := range t.committed {
		for _, result := range text {
			entries = append(entries, entry{result, i, false})
		}
		if d := t.drafts[i]; !d.At.IsZero() {
			entries = append(entries, entry{d, i, true})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].At.Before(entries[j].At) })
	var sections []timelineSection
	var lastResult time.Time
	for _, e := range entries {
		if strings.TrimSpace(e.Text) == "" {
			continue
		}
		if len(sections) == 0 || e.At.Sub(lastResult) >= previewGap || e.At.Sub(sections[len(sections)-1].at) >= previewInterval {
			sections = append(sections, timelineSection{at: e.At})
		}
		section := &sections[len(sections)-1]
		if e.draft {
			section.drafts[e.lane] = e.Text
		} else {
			section.committed[e.lane] = append(section.committed[e.lane], e.Text)
		}
		if e.Through.After(lastResult) {
			lastResult = e.Through
		}
	}
	return sections
}

func (m *Model) rebuildTimeline(columns bool) {
	v, t := &m.transcript, &m.timeline
	previous := t.markers
	t.markers = nil
	var lines []string
	for _, section := range t.sections() {
		stamp := formatDuration(max(0, section.at.Sub(m.startTime)))
		stamp = strings.TrimPrefix(stamp, "00:")
		t.markers = append(t.markers, timelineMarker{section.at, len(lines)})
		lines = append(lines, infoStyle.Render(ansi.Truncate(stamp, v.width, "…")))
		lines = append(lines, section.rows(v.width, columns)...)
	}
	if !v.IsAutoScroll() && len(previous) > 0 && len(t.markers) > 0 {
		// Preserve the timestamp at the top when wrapping or a late result
		// changes the number of rows above it.
		offset := v.viewport.YOffset
		old := sort.Search(len(previous), func(i int) bool { return previous[i].row > offset }) - 1
		if old >= 0 {
			next := sort.Search(len(t.markers), func(i int) bool { return t.markers[i].at.After(previous[old].at) }) - 1
			if next >= 0 {
				end := len(lines)
				if next+1 < len(t.markers) {
					end = t.markers[next+1].row
				}
				v.viewport.YOffset = min(end-1, t.markers[next].row+offset-previous[old].row)
			}
		}
	}
	v.setContent(strings.Join(lines, "\n"))
}

func (s timelineSection) rows(width int, columns bool) []string {
	if columns {
		left := (width - 3) / 2
		us := strings.Split(wrapTranscript(strings.Join(s.committed[0], " "), s.drafts[0], left, ""), "\n")
		them := strings.Split(wrapTranscript(strings.Join(s.committed[1], " "), s.drafts[1], width-left-3, ""), "\n")
		rows := make([]string, max(len(us), len(them)))
		for i := range rows {
			var a, b string
			if i < len(us) {
				a = us[i]
			}
			if i < len(them) {
				b = them[i]
			}
			rows[i] = timelineColumns(a, b, width)
		}
		return rows
	}

	var rows []string
	for lane, label := range sideLabels {
		if len(s.committed[lane]) == 0 && strings.TrimSpace(s.drafts[lane]) == "" {
			continue
		}
		prefix := label + "  "
		if width <= len(prefix) {
			prefix = ""
		}
		text := wrapTranscript(strings.Join(s.committed[lane], " "), s.drafts[lane], width-len(prefix), "")
		for i, row := range strings.Split(text, "\n") {
			if i == 0 {
				rows = append(rows, infoStyle.Render(prefix)+row)
			} else {
				rows = append(rows, strings.Repeat(" ", len(prefix))+row)
			}
		}
	}
	return rows
}

func timelineColumns(us, them string, width int) string {
	left := (width - 3) / 2
	return us + strings.Repeat(" ", left-ansi.StringWidth(us)) + dimStyle.Render(" │ ") +
		them + strings.Repeat(" ", width-left-3-ansi.StringWidth(them))
}
