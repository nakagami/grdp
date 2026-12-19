package rdpgfx

import (
	"encoding/binary"
	"sync/atomic"
	"testing"
	"time"
)

func solidFillPacket(surfaceID uint16) []byte {
	const bodyLen = 16
	data := make([]byte, headerSize+bodyLen)
	binary.LittleEndian.PutUint16(data[0:], cmdidSolidFill)
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)))
	body := data[headerSize:]
	binary.LittleEndian.PutUint16(body[0:], surfaceID)
	binary.LittleEndian.PutUint16(body[6:], 1)
	binary.LittleEndian.PutUint16(body[8:], 0)
	binary.LittleEndian.PutUint16(body[10:], 0)
	binary.LittleEndian.PutUint16(body[12:], 1)
	binary.LittleEndian.PutUint16(body[14:], 1)
	return data
}

func TestCloseWaitsForDecodeLoopCallback(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	g := NewGfxHandler(func([]BitmapUpdate) {
		close(started)
		<-release
	})
	g.surfaces[1] = &surface{width: 1, height: 1, data: make([]byte, 4), mapped: true}
	g.decodeCh <- decodePkt{data: solidFillPacket(1)}

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("bitmap callback did not start")
	}

	g.Close()
	if g.Wait(20 * time.Millisecond) {
		t.Fatal("Wait returned while decode callback was still running")
	}
	close(release)
	if !g.Wait(time.Second) {
		t.Fatal("decode loop did not stop after callback returned")
	}
}

func TestCloseSuppressesAsyncRecoveryCallbacks(t *testing.T) {
	g := NewGfxHandler(nil)
	var decoderBroken, keyframe atomic.Int32
	g.SetDecoderBrokenCallback(func() { decoderBroken.Add(1) })
	g.SetKeyframeRequestFunc(func() { keyframe.Add(1) })
	g.Close()

	g.fireDecoderBroken()
	g.fireKeyframeRequest()
	time.Sleep(10 * time.Millisecond)

	if decoderBroken.Load() != 0 || keyframe.Load() != 0 {
		t.Fatalf("callbacks fired after close: decoderBroken=%d keyframe=%d",
			decoderBroken.Load(), keyframe.Load())
	}
	if !g.Wait(time.Second) {
		t.Fatal("decode loop did not stop")
	}
}

func TestAVC444StallThrottleIsClearedOnSuccessfulDecode(t *testing.T) {
	g := NewGfxHandler(nil)
	defer g.Close()

	g.SetQueueDepthHint(avcHWStallQueueDepthHint)
	if got := g.queueDepthHint.Load(); got != avcHWStallQueueDepthHint {
		t.Fatalf("stall throttle = %d, want %d", got, avcHWStallQueueDepthHint)
	}

	g.noteSuccessfulDecode()
	g.SetQueueDepthHint(0)
	if got := g.queueDepthHint.Load(); got != 0 {
		t.Fatalf("queue depth after recovery = %d, want 0", got)
	}
}
