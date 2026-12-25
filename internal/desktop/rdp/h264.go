// Adapted for pshell from Motty 0cfd8f78 under the Apache License, Version 2.0.

package rdp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/shibukawa/hwmediacodec"

	"pshell/internal/rdpcore/protocol/egfx"
)

// h264Supported reports whether this machine has an H.264 decoder the app can
// use. It runs once per process: the probe opens and closes a real decoder, and
// a session that advertises AVC to the server must have one to show the
// pictures. A machine without a decoder keeps the old behavior, where the
// server paints with RemoteFX or ClearCodec instead.
var h264Supported = sync.OnceValue(func() bool {
	decoder, err := hwmediacodec.NewDecoder(context.Background(), hwmediacodec.H264)
	if err != nil {
		return false
	}
	_ = decoder.Close()
	return true
})

// newH264Decoder opens the decoder of one AVC surface. The platform engine is
// the operating system's: VideoToolbox on macOS, Media Foundation on Windows
// and VA-API, Intel VPL or NVDEC on Linux, loaded at run time without cgo.
func newH264Decoder() (egfx.H264Decoder, error) {
	decoder, err := hwmediacodec.NewDecoder(context.Background(), hwmediacodec.H264,
		hwmediacodec.WithOutputFormat(hwmediacodec.RGBA),
		hwmediacodec.WithDecodeOrder())
	if err != nil {
		return nil, err
	}
	return &h264Decoder{decoder: decoder, format: hwmediacodec.RGBA}, nil
}

// h264Decoder adapts the platform decoder to the graphics pipeline's per-surface
// interface. It is used from the client's receive goroutine only; Close is
// serialized against Decode by the pipeline handler.
type h264Decoder struct {
	decoder hwmediacodec.Decoder
	format  hwmediacodec.PixelFormat
	// held 保存最近一次 Decode 或 DecodeYUV420 返回的解码帧，零拷贝借给调用方，下一次调用时归还。
	held *hwmediacodec.Frame
}

// ensureFormat 在表面需要在 AVC420（RGBA）与 AVC444（NV12 完整编码帧）之间切换输出格式时重新打开平台解码器。
func (d *h264Decoder) ensureFormat(ctx context.Context, format hwmediacodec.PixelFormat) error {
	if d.decoder != nil && d.format == format {
		return nil
	}
	d.releaseHeld()
	if d.decoder != nil {
		_ = d.decoder.Close()
		d.decoder = nil
	}
	opts := []hwmediacodec.DecoderOption{
		hwmediacodec.WithOutputFormat(format),
		hwmediacodec.WithDecodeOrder(),
	}
	if format == hwmediacodec.NV12 {
		// AVC444 / AVC444v2 将辅助色度视图放在宏块填充行和对齐列中，不能裁剪为可见显示区域。
		opts = append(opts, hwmediacodec.WithCodedFrame())
	}
	decoder, err := hwmediacodec.NewDecoder(ctx, hwmediacodec.H264, opts...)
	if err != nil {
		return fmt.Errorf("h264: opening the decoder in format %d: %w", format, err)
	}
	d.decoder = decoder
	d.format = format
	return nil
}

// releaseHeld gives the last returned picture back to the platform decoder.
func (d *h264Decoder) releaseHeld() {
	if d.held != nil {
		d.held.Release()
		d.held = nil
	}
}

// Decode feeds one access unit and returns the picture it produced, if any.
func (d *h264Decoder) Decode(accessUnit []byte) ([]byte, int, int, int, error) {
	d.releaseHeld()
	if len(accessUnit) == 0 {
		return nil, 0, 0, 0, nil
	}
	ctx := context.Background()
	if err := d.ensureFormat(ctx, hwmediacodec.RGBA); err != nil {
		return nil, 0, 0, 0, err
	}
	packet := hwmediacodec.Packet{Data: accessUnit}
	var pix []byte
	var stride, width, height int
	err := d.decoder.Send(ctx, packet)
	if errors.Is(err, hwmediacodec.ErrAgain) {
		// The decoder is saturated: take the picture it holds, then hand it
		// this unit. Dropping that picture would stall a stream that is one
		// frame behind.
		p, s, w, h, recvErr := d.receive(ctx)
		if recvErr != nil {
			return nil, 0, 0, 0, recvErr
		}
		pix, stride, width, height = p, s, w, h
		// The decoder needs this picture back before it takes another unit,
		// so the one in hand is the last it will give for it.
		if pix != nil {
			pix = append([]byte(nil), pix...)
			d.releaseHeld()
		}
		err = d.decoder.Send(ctx, packet)
	}
	if errors.Is(err, io.EOF) {
		return pix, stride, width, height, nil
	}
	if err != nil {
		return nil, 0, 0, 0, fmt.Errorf("h264: sending an access unit: %w", err)
	}
	p, s, w, h, err := d.receive(ctx)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if p != nil {
		pix, stride, width, height = p, s, w, h
	}
	return pix, stride, width, height, nil
}

// receive keeps the newest picture the decoder has in d.held and returns its
// pixels. Frames older than the newest one, which a reordering stream can
// deliver in the same call, are released unread: a remote desktop shows the
// latest picture, not every intermediate one.
func (d *h264Decoder) receive(ctx context.Context) ([]byte, int, int, int, error) {
	var pix []byte
	var stride, width, height int
	for {
		frame, err := d.decoder.Receive(ctx)
		if errors.Is(err, hwmediacodec.ErrAgain) || errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, 0, 0, 0, fmt.Errorf("h264: receiving a picture: %w", err)
		}
		if len(frame.Planes) == 0 || len(frame.Planes[0]) == 0 || len(frame.Strides) == 0 || frame.Width <= 0 || frame.Height <= 0 {
			frame.Release()
			continue
		}
		stride = frame.Strides[0]
		if stride < frame.Width*4 {
			frame.Release()
			return nil, 0, 0, 0, fmt.Errorf("h264: picture stride %d is narrower than %d pixels", stride, frame.Width)
		}
		need := stride * frame.Height
		if len(frame.Planes[0]) < need {
			frame.Release()
			return nil, 0, 0, 0, fmt.Errorf("h264: picture plane holds %d bytes, need %d", len(frame.Planes[0]), need)
		}
		d.releaseHeld()
		d.held = frame
		pix, width, height = frame.Planes[0][:need], frame.Width, frame.Height
	}
	return pix, stride, width, height, nil
}

// DecodeYUV420 送入一个 H.264 访问单元并返回 NV12 平面（保留 AVC444 辅助视图所需的编码尺寸与宏块填充）。
func (d *h264Decoder) DecodeYUV420(accessUnit []byte) (egfx.H264YUV420, bool, error) {
	d.releaseHeld()
	if len(accessUnit) == 0 {
		return egfx.H264YUV420{}, false, nil
	}
	ctx := context.Background()
	if err := d.ensureFormat(ctx, hwmediacodec.NV12); err != nil {
		return egfx.H264YUV420{}, false, err
	}
	packet := hwmediacodec.Packet{Data: accessUnit}
	err := d.decoder.Send(ctx, packet)
	if errors.Is(err, hwmediacodec.ErrAgain) {
		// 与 Decode 相同的饱和处理：先取出解码器持有的画面归还缓冲槽，再送入新访问单元。
		prior, priorOK, recvErr := d.receiveYUV420(ctx)
		if recvErr != nil {
			return egfx.H264YUV420{}, false, recvErr
		}
		if priorOK {
			prior = copyYUV420(prior)
		}
		d.releaseHeld()
		err = d.decoder.Send(ctx, packet)
		if errors.Is(err, io.EOF) {
			return prior, priorOK, nil
		}
		if err != nil {
			return egfx.H264YUV420{}, false, fmt.Errorf("h264: sending an access unit: %w", err)
		}
		picture, ok, recvErr := d.receiveYUV420(ctx)
		if recvErr != nil {
			return egfx.H264YUV420{}, false, recvErr
		}
		if ok {
			return picture, true, nil
		}
		return prior, priorOK, nil
	}
	if errors.Is(err, io.EOF) {
		return egfx.H264YUV420{}, false, nil
	}
	if err != nil {
		return egfx.H264YUV420{}, false, fmt.Errorf("h264: sending an access unit: %w", err)
	}
	return d.receiveYUV420(ctx)
}

// receiveYUV420 将解码器最新的 NV12 帧保存在 d.held 中并返回平面视图。
func (d *h264Decoder) receiveYUV420(ctx context.Context) (egfx.H264YUV420, bool, error) {
	var picture egfx.H264YUV420
	ok := false
	for {
		frame, err := d.decoder.Receive(ctx)
		if errors.Is(err, hwmediacodec.ErrAgain) || errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return egfx.H264YUV420{}, false, fmt.Errorf("h264: receiving a picture: %w", err)
		}
		if frame.Format != hwmediacodec.NV12 || len(frame.Planes) < 2 || len(frame.Strides) < 2 ||
			len(frame.Planes[0]) == 0 || len(frame.Planes[1]) == 0 ||
			frame.Strides[0] <= 0 || frame.Strides[1] <= 0 || frame.Width <= 0 || frame.Height <= 0 {
			frame.Release()
			continue
		}
		yStride, uvStride := frame.Strides[0], frame.Strides[1]
		yRows := frame.Height
		uvRows := frame.Height/2 + frame.Height%2
		uvRowBytes := (frame.Width/2 + frame.Width%2) * 2
		if yStride < frame.Width || uvStride < uvRowBytes ||
			yRows > len(frame.Planes[0])/yStride || uvRows > len(frame.Planes[1])/uvStride {
			frame.Release()
			return egfx.H264YUV420{}, false, fmt.Errorf("h264: NV12 picture %dx%d does not fit its planes (strides %d, %d)", frame.Width, frame.Height, yStride, uvStride)
		}
		d.releaseHeld()
		d.held = frame
		picture = egfx.H264YUV420{
			Y: frame.Planes[0][:yStride*yRows], UV: frame.Planes[1][:uvStride*uvRows],
			YStride: yStride, UVStride: uvStride,
			Width: frame.Width, Height: frame.Height,
		}
		ok = true
	}
	return picture, ok, nil
}

func copyYUV420(p egfx.H264YUV420) egfx.H264YUV420 {
	p.Y = append([]byte(nil), p.Y...)
	p.UV = append([]byte(nil), p.UV...)
	return p
}

// Close releases the platform decoder.
func (d *h264Decoder) Close() {
	d.releaseHeld()
	if d.decoder != nil {
		_ = d.decoder.Close()
		d.decoder = nil
	}
}
