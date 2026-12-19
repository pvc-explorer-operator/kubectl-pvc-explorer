package commands

import (
	"fmt"
	"io"
	"os"
	"strings"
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
	if n <= 0 || p.done {
		return
	}
	p.current += n
	now := p.now()
	if p.current < p.total && now.Sub(p.lastDraw) < progressInterval {
		return
	}
	p.draw(now)
}

func (p *progressBar) Finish() {
	if p.done {
		return
	}
	p.done = true
	if p.out == nil || p.total <= 0 {
		return
	}
	p.draw(p.now())
	_, _ = io.WriteString(p.out, "\n")
}

func (p *progressBar) draw(now time.Time) {
	if p.out == nil || p.total <= 0 {
		return
	}
	p.lastDraw = now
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

	line := fmt.Sprintf("%s %s / %s [%s] %3.0f%% %s/s ETA %s",
		p.label,
		humanBytes(uint64(cur)),
		humanBytes(uint64(p.total)),
		bar,
		frac*100,
		humanBytes(uint64(speed)),
		formatETA(eta),
	)
	padding := ""
	if p.lastLen > len(line) {
		padding = strings.Repeat(" ", p.lastLen-len(line))
	}
	p.lastLen = len(line)
	_, _ = io.WriteString(p.out, "\r"+line+padding)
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
