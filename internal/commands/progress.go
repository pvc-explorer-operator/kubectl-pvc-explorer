package commands

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

const (
	// progressThreshold is the file size above which cp shows a progress bar.
	progressThreshold = 1 << 20
	progressWidth     = 24
	progressInterval  = 100 * time.Millisecond
)

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

type progressBar struct {
	out      io.Writer
	group    *progressGroup
	label    string
	total    int64
	current  int64
	start    time.Time
	now      func() time.Time
	lastDraw time.Time
	lastLen  int
	done     bool
}

func newProgressBar(out io.Writer, label string, total int64) *progressBar {
	now := time.Now
	start := now()
	return &progressBar{
		out:   out,
		label: label,
		total: total,
		start: start,
		now:   now,
	}
}

func (p *progressBar) Add(n int64) {
	if n <= 0 {
		return
	}
	if p.group != nil {
		p.group.mu.Lock()
		defer p.group.mu.Unlock()
		if p.done {
			return
		}
		p.current += n
		now := p.now()
		if p.current < p.total && now.Sub(p.lastDraw) < progressInterval {
			return
		}
		p.lastDraw = now
		p.group.renderLocked(now)
		return
	}
	if p.done {
		return
	}
	p.current += n
	now := p.now()
	if p.current < p.total && now.Sub(p.lastDraw) < progressInterval {
		return
	}
	p.lastDraw = now
	p.drawStandalone(now)
}

func (p *progressBar) Finish() {
	if p.group != nil {
		p.group.mu.Lock()
		defer p.group.mu.Unlock()
		if p.done {
			return
		}
		p.done = true
		if p.out == nil || p.total <= 0 {
			return
		}
		p.group.finishLocked(p, p.now())
		return
	}
	if p.done {
		return
	}
	p.done = true
	if p.out == nil || p.total <= 0 {
		return
	}
	p.drawStandalone(p.now())
	_, _ = io.WriteString(p.out, "\n")
}

func (p *progressBar) drawStandalone(now time.Time) {
	if p.out == nil || p.total <= 0 {
		return
	}
	p.lastDraw = now
	line := formatProgressLine(p, now)
	padding := ""
	if p.lastLen > len(line) {
		padding = strings.Repeat(" ", p.lastLen-len(line))
	}
	p.lastLen = len(line)
	_, _ = io.WriteString(p.out, "\r"+line+padding)
}

func formatProgressLine(p *progressBar, now time.Time) string {
	if p.total <= 0 {
		return ""
	}
	cur := p.current
	if cur > p.total {
		cur = p.total
	}
	if cur < 0 {
		cur = 0
	}

	elapsed := now.Sub(p.start)
	if elapsed <= 0 {
		elapsed = time.Millisecond
	}
	speed := float64(cur) / elapsed.Seconds()

	remaining := float64(p.total-cur) / speed
	if speed <= 0 || remaining < 0 {
		remaining = 0
	}
	eta := time.Duration(remaining * float64(time.Second))

	frac := float64(cur) / float64(p.total)
	filled := int(frac * float64(progressWidth))
	if filled > progressWidth {
		filled = progressWidth
	}
	if filled < 0 {
		filled = 0
	}
	bar := strings.Repeat("#", filled) + strings.Repeat("-", progressWidth-filled)

	return fmt.Sprintf("%s %s / %s [%s] %3.0f%% %s/s ETA %s",
		p.label,
		humanBytes(uint64(cur)),
		humanBytes(uint64(p.total)),
		bar,
		frac*100,
		humanBytes(uint64(speed)),
		formatETA(eta),
	)
}

func formatETA(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int64(d.Round(time.Second) / time.Second)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

type progressReader struct {
	r   io.Reader
	bar *progressBar
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.bar.Add(int64(n))
	}
	return n, err
}

// progressGroup renders multiple concurrent progress bars as a single
// redrawn block so parallel transfers do not overwrite each other.
type progressGroup struct {
	mu    sync.Mutex
	out   io.Writer
	bars  []*progressBar
	drawn int
}

func newProgressGroup(out io.Writer) *progressGroup {
	return &progressGroup{out: out}
}

func (g *progressGroup) add(label string, total int64) *progressBar {
	now := time.Now
	p := &progressBar{
		out:   g.out,
		group: g,
		label: label,
		total: total,
		start: now(),
		now:   now,
	}
	g.mu.Lock()
	g.bars = append(g.bars, p)
	g.mu.Unlock()
	return p
}

func (g *progressGroup) renderLocked(now time.Time) {
	var sb strings.Builder
	if g.drawn > 0 {
		fmt.Fprintf(&sb, "\r\033[%dA", g.drawn)
	}
	lines := len(g.bars)
	total := g.drawn
	if lines > total {
		total = lines
	}
	for i := 0; i < total; i++ {
		sb.WriteString("\r\033[K")
		if i < lines {
			sb.WriteString(formatProgressLine(g.bars[i], now))
		}
		sb.WriteString("\n")
	}
	g.drawn = lines
	_, _ = io.WriteString(g.out, sb.String())
}

func (g *progressGroup) finishLocked(b *progressBar, now time.Time) {
	idx := -1
	for i, bar := range g.bars {
		if bar == b {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	g.bars = append(g.bars[:idx], g.bars[idx+1:]...)

	var sb strings.Builder
	if g.drawn > 0 {
		fmt.Fprintf(&sb, "\r\033[%dA", g.drawn)
	}
	sb.WriteString("\r\033[K")
	sb.WriteString(formatProgressLine(b, now))
	sb.WriteString("\n")
	for _, bar := range g.bars {
		sb.WriteString("\r\033[K")
		sb.WriteString(formatProgressLine(bar, now))
		sb.WriteString("\n")
	}
	printed := 1 + len(g.bars)
	for i := printed; i < g.drawn; i++ {
		sb.WriteString("\r\033[K\n")
	}
	g.drawn = len(g.bars)
	_, _ = io.WriteString(g.out, sb.String())
}
