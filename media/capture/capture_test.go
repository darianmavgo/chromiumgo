package capture

import (
	"testing"
	"time"
)

func TestSyntheticVideoAndAudioCapture(t *testing.T) {
	reg := NewRegistry()
	defer reg.Close()

	devs := reg.EnumerateDevices()
	if len(devs) < 3 {
		t.Fatalf("expected at least 3 devices, got %d", len(devs))
	}

	tracks, err := reg.GetUserMedia(true, true, 320, 180, 30)
	if err != nil {
		t.Fatalf("GetUserMedia: %v", err)
	}
	if len(tracks) != 2 {
		t.Fatalf("expected 2 tracks, got %d", len(tracks))
	}
	vt, at := tracks[0], tracks[1]
	if vt.Kind != "video" || at.Kind != "audio" {
		t.Fatalf("unexpected kinds: %s, %s", vt.Kind, at.Kind)
	}
	vf := vt.LatestVideo()
	if vf == nil || vf.Image == nil || vf.Width != 320 || vf.Height != 180 {
		t.Fatalf("invalid initial video frame: %+v", vf)
	}
	// Verify SMPTE bars have non-black color pixels.
	c := vf.Image.NRGBAAt(10, 10)
	if c.R < 150 || c.A != 255 {
		t.Fatalf("expected bright color bar pixel at (10,10), got %+v", c)
	}

	// Wait for at least one ticked frame and audio chunk.
	gotNext := make(chan struct{}, 1)
	vt.SetOnVideo(func(f *VideoFrame) {
		if f.Seq > 0 {
			select {
			case gotNext <- struct{}{}:
			default:
			}
		}
	})
	select {
	case <-gotNext:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for next video frame")
	}

	ac := at.LatestAudio()
	if ac == nil || ac.SampleRate != 48000 || len(ac.Samples) != 960 {
		t.Fatalf("invalid audio chunk: %+v", ac)
	}
	reg.StopTrack(vt.ID)
	if !vt.Stopped() {
		t.Fatal("expected video track to be stopped")
	}
}
