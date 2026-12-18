// Package capture implements pure-Go (CGO_ENABLED=0) media device enumeration
// and live video/audio track capture for navigator.mediaDevices.getUserMedia (GM7).
package capture

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// DeviceInfo mirrors W3C MediaDeviceInfo.
type DeviceInfo struct {
	DeviceID string `json:"deviceId"`
	GroupID  string `json:"groupId"`
	Kind     string `json:"kind"` // "videoinput", "audioinput", "audiooutput"
	Label    string `json:"label"`
}

// VideoFrame is one rasterized RGBA video frame from a video capture track.
type VideoFrame struct {
	Width     int
	Height    int
	Seq       uint64
	Timestamp time.Duration
	Image     *image.NRGBA
}

// AudioChunk is one 20ms block of mono float32 PCM samples (-1..+1).
type AudioChunk struct {
	SampleRate int
	Channels   int
	Seq        uint64
	Samples    []float32
}

// Track is a live audio or video MediaStreamTrack backed by a capture source.
type Track struct {
	ID         string
	Kind       string // "video" or "audio"
	Label      string
	Width      int
	Height     int
	FrameRate  int
	SampleRate int

	enabled atomic.Bool
	stopped atomic.Bool
	stopCh  chan struct{}
	stopMu  sync.Mutex

	mu          sync.RWMutex
	latestVideo *VideoFrame
	latestAudio *AudioChunk
	onVideo     func(*VideoFrame)
	onAudio     func(*AudioChunk)
}

func (t *Track) Enabled() bool     { return t.enabled.Load() }
func (t *Track) SetEnabled(v bool) { t.enabled.Store(v) }
func (t *Track) Stopped() bool     { return t.stopped.Load() }

// LatestVideo returns the most recently captured video frame, if any.
func (t *Track) LatestVideo() *VideoFrame {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.latestVideo
}

// LatestAudio returns the most recently captured audio chunk, if any.
func (t *Track) LatestAudio() *AudioChunk {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.latestAudio
}

// SetOnVideo registers a callback invoked on each newly generated video frame.
func (t *Track) SetOnVideo(fn func(*VideoFrame)) {
	t.mu.Lock()
	t.onVideo = fn
	t.mu.Unlock()
}

// SetOnAudio registers a callback invoked on each newly generated audio chunk.
func (t *Track) SetOnAudio(fn func(*AudioChunk)) {
	t.mu.Lock()
	t.onAudio = fn
	t.mu.Unlock()
}

// Stop terminates capture and releases background tickers.
func (t *Track) Stop() {
	t.stopMu.Lock()
	defer t.stopMu.Unlock()
	if t.stopped.Swap(true) {
		return
	}
	close(t.stopCh)
}

// Registry manages active capture tracks for a browser page or session.
type Registry struct {
	mu     sync.Mutex
	nextID int
	tracks map[string]*Track
}

// NewRegistry returns an initialized media capture registry.
func NewRegistry() *Registry {
	return &Registry{tracks: map[string]*Track{}}
}

// EnumerateDevices returns the available virtual/system media devices.
func (r *Registry) EnumerateDevices() []DeviceInfo {
	return []DeviceInfo{
		{DeviceID: "chromiumgo-cam-0", GroupID: "chromiumgo-av", Kind: "videoinput", Label: "ChromiumGo Virtual Camera (640x360)"},
		{DeviceID: "chromiumgo-mic-0", GroupID: "chromiumgo-av", Kind: "audioinput", Label: "ChromiumGo Virtual Microphone (48kHz)"},
		{DeviceID: "chromiumgo-spk-0", GroupID: "chromiumgo-av", Kind: "audiooutput", Label: "ChromiumGo Default Speaker"},
	}
}

// GetUserMedia opens requested synthetic video and/or audio tracks.
func (r *Registry) GetUserMedia(wantVideo, wantAudio bool, width, height, fps int) ([]*Track, error) {
	if !wantVideo && !wantAudio {
		return nil, fmt.Errorf("capture: neither video nor audio requested")
	}
	if width <= 0 {
		width = 640
	}
	if height <= 0 {
		height = 360
	}
	if fps <= 0 || fps > 60 {
		fps = 30
	}

	r.mu.Lock()
	var out []*Track
	if wantVideo {
		r.nextID++
		id := fmt.Sprintf("video-%d", r.nextID)
		vt := newSyntheticVideoTrack(id, width, height, fps)
		r.tracks[id] = vt
		out = append(out, vt)
	}
	if wantAudio {
		r.nextID++
		id := fmt.Sprintf("audio-%d", r.nextID)
		at := newSyntheticAudioTrack(id, 48000, 440.0)
		r.tracks[id] = at
		out = append(out, at)
	}
	r.mu.Unlock()
	return out, nil
}

// Track looks up an active track by ID.
func (r *Registry) Track(id string) *Track {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tracks[id]
}

// StopTrack stops and removes a single track by ID.
func (r *Registry) StopTrack(id string) {
	r.mu.Lock()
	tr := r.tracks[id]
	delete(r.tracks, id)
	r.mu.Unlock()
	if tr != nil {
		tr.Stop()
	}
}

// Close stops every active track in the registry.
func (r *Registry) Close() {
	r.mu.Lock()
	all := make([]*Track, 0, len(r.tracks))
	for _, tr := range r.tracks {
		all = append(all, tr)
	}
	r.tracks = map[string]*Track{}
	r.mu.Unlock()
	for _, tr := range all {
		tr.Stop()
	}
}

func newSyntheticVideoTrack(id string, w, h, fps int) *Track {
	tr := &Track{
		ID:        id,
		Kind:      "video",
		Label:     fmt.Sprintf("ChromiumGo Virtual Camera (%dx%d)", w, h),
		Width:     w,
		Height:    h,
		FrameRate: fps,
		stopCh:    make(chan struct{}),
	}
	tr.enabled.Store(true)
	// Emit frame 0 immediately so synchronous callers have a valid frame right away.
	tr.latestVideo = &VideoFrame{
		Width:  w,
		Height: h,
		Seq:    0,
		Image:  renderColorBars(w, h, 0, true),
	}
	interval := time.Second / time.Duration(fps)
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		var seq uint64
		start := time.Now()
		for {
			select {
			case <-tr.stopCh:
				return
			case <-ticker.C:
				seq++
				frame := &VideoFrame{
					Width:     w,
					Height:    h,
					Seq:       seq,
					Timestamp: time.Since(start),
					Image:     renderColorBars(w, h, seq, tr.Enabled()),
				}
				tr.mu.Lock()
				tr.latestVideo = frame
				cb := tr.onVideo
				tr.mu.Unlock()
				if cb != nil {
					cb(frame)
				}
			}
		}
	}()
	return tr
}

var smpteBars = [7]color.NRGBA{
	{R: 192, G: 192, B: 192, A: 255}, // white/gray
	{R: 192, G: 192, B: 0, A: 255},   // yellow
	{R: 0, G: 192, B: 192, A: 255},   // cyan
	{R: 0, G: 192, B: 0, A: 255},     // green
	{R: 192, G: 0, B: 192, A: 255},   // magenta
	{R: 192, G: 0, B: 0, A: 255},     // red
	{R: 0, G: 0, B: 192, A: 255},     // blue
}

func renderColorBars(w, h int, seq uint64, enabled bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if !enabled {
		// Muted camera -> solid dark frame.
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 18, 18, 22, 255
		}
		return img
	}
	barW := max(w/len(smpteBars), 1)
	sweepX := int((seq * 6) % uint64(max(w, 1)))
	sweepW := max(w/16, 8)
	bandTop := h * 3 / 4
	bandBot := h * 7 / 8
	for y := 0; y < h; y++ {
		rowOff := y * img.Stride
		inBand := y >= bandTop && y < bandBot
		for x := 0; x < w; x++ {
			var c color.NRGBA
			if inBand {
				if x >= sweepX && x < sweepX+sweepW {
					c = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
				} else {
					c = color.NRGBA{R: 28, G: 32, B: 40, A: 255}
				}
			} else {
				idx := x / barW
				if idx >= len(smpteBars) {
					idx = len(smpteBars) - 1
				}
				c = smpteBars[idx]
			}
			off := rowOff + x*4
			img.Pix[off] = c.R
			img.Pix[off+1] = c.G
			img.Pix[off+2] = c.B
			img.Pix[off+3] = c.A
		}
	}
	return img
}

func newSyntheticAudioTrack(id string, sampleRate int, freqHz float64) *Track {
	tr := &Track{
		ID:         id,
		Kind:       "audio",
		Label:      fmt.Sprintf("ChromiumGo Virtual Microphone (%dHz)", sampleRate),
		SampleRate: sampleRate,
		stopCh:     make(chan struct{}),
	}
	tr.enabled.Store(true)
	samplesPer20ms := sampleRate / 50
	genChunk := func(seq uint64) *AudioChunk {
		buf := make([]float32, samplesPer20ms)
		if tr.Enabled() {
			base := float64(seq * uint64(samplesPer20ms))
			step := 2 * math.Pi * freqHz / float64(sampleRate)
			for i := range buf {
				buf[i] = float32(0.15 * math.Sin((base+float64(i))*step))
			}
		}
		return &AudioChunk{
			SampleRate: sampleRate,
			Channels:   1,
			Seq:        seq,
			Samples:    buf,
		}
	}
	tr.latestAudio = genChunk(0)
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		var seq uint64
		for {
			select {
			case <-tr.stopCh:
				return
			case <-ticker.C:
				seq++
				chunk := genChunk(seq)
				tr.mu.Lock()
				tr.latestAudio = chunk
				cb := tr.onAudio
				tr.mu.Unlock()
				if cb != nil {
					cb(chunk)
				}
			}
		}
	}()
	return tr
}
