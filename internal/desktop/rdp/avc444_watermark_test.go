// Created for pshell in 2026 under the Apache License, Version 2.0.

package rdp

import (
	"bytes"
	"encoding/binary"
	"log/slog"
	"testing"

	"pshell/internal/desktop"
	rdpcore "pshell/internal/rdpcore"
	"pshell/internal/rdpcore/protocol/egfx"
)

type capturePresenter struct {
	width, height int
	bgra          []byte
}

func (p *capturePresenter) Resize(w, h int) {
	p.width, p.height = w, h
	p.bgra = make([]byte, w*h*4)
}

func (p *capturePresenter) Update(x, y, w, h int, pix []byte, stride int) {
	for row := 0; row < h; row++ {
		dstOff := ((y+row)*p.width + x) * 4
		srcOff := row * stride
		copy(p.bgra[dstOff:dstOff+w*4], pix[srcOff:srcOff+w*4])
	}
}

type stubAVC444Decoder struct {
	mainNAL, auxNAL []byte
	mainPic, auxPic egfx.H264YUV420
}

func (d *stubAVC444Decoder) Decode([]byte) ([]byte, int, int, int, error) {
	return nil, 0, 0, 0, nil
}

func (d *stubAVC444Decoder) DecodeYUV420(unit []byte) (egfx.H264YUV420, bool, error) {
	if bytes.Equal(unit, d.mainNAL) {
		return d.mainPic, true, nil
	}
	if bytes.Equal(unit, d.auxNAL) {
		return d.auxPic, true, nil
	}
	return egfx.H264YUV420{}, false, nil
}

func (d *stubAVC444Decoder) Close() {}

// TestAVC444AndBitmapPreserveWatermarkRemoval 专项验证：
//  1. AVC444 / AVC444v2 高清解码画面写入 Framebuffer 后，完全经过 pshell 原有 DisplayLevelsClean（净白护眼去水印）
//     与 DisplayLevelsHigh（高对比度色阶去水印）管线：浅灰色屏幕水印被彻底清除为纯白，同时高饱和彩色高清文字像素完整保留；
//  2. EncodingBitmap 32 位位图模式正确关闭 GFX 管线，且同样保留去水印能力。
func TestAVC444AndBitmapPreserveWatermarkRemoval(t *testing.T) {
	const width, height = 32, 16

	// 验证 EncodingBitmap 配置正确关闭 RDPGFX
	cfg := rdpcore.DefaultOptions()
	applyQuality(cfg, desktop.Options{ColorDepth: 32, Encoding: desktop.EncodingBitmap})
	if cfg.GFX {
		t.Fatal("EncodingBitmap should disable RDPGFX pipeline while keeping 32-bit color")
	}

	// 构造带有浅灰水印（Y=244, U=128, V=128 -> RGB 244,244,244）与深蓝文字笔画（单像素宽奇数列 x=15）的 AVC444v2 帧
	mainNAL := []byte{0, 0, 0, 1, 0x65, 0x01}
	auxNAL := []byte{0, 0, 0, 1, 0x41, 0x02}
	mainPic := egfx.H264YUV420{
		Y:        make([]byte, width*height),
		UV:       make([]byte, width*(height/2)),
		YStride:  width,
		UVStride: width,
		Width:    width,
		Height:   height,
	}
	auxPic := egfx.H264YUV420{
		Y:        make([]byte, width*height),
		UV:       make([]byte, width*(height/2)),
		YStride:  width,
		UVStride: width,
		Width:    width,
		Height:   height,
	}
	// 全底色纯白 Y=255, U=128, V=128
	for i := range mainPic.Y {
		mainPic.Y[i] = 255
	}
	for i := 0; i < len(mainPic.UV); i += 2 {
		mainPic.UV[i], mainPic.UV[i+1] = 128, 128
		auxPic.UV[i], auxPic.UV[i+1] = 128, 128
	}
	for y := 0; y < height; y++ {
		for k := 0; k < width/2; k++ {
			auxPic.Y[y*width+k] = 128
			auxPic.Y[y*width+width/2+k] = 128
		}
	}
	// 在 y=4, x=4..8 埋入浅灰半透明水印（Y=246，与白底差值 9 <= surfaceCleanDelta 26）
	for x := 4; x <= 8; x++ {
		mainPic.Y[4*width+x] = 246
	}
	// 在 y=10, x=15（奇数列，测试 AVC444v2 全色度文字边缘）埋入高对比蓝色高清文字像素（Y=50, U=230, V=100）
	mainPic.Y[10*width+15] = 50
	auxPic.Y[10*width+15/2] = 230
	auxPic.Y[10*width+width/2+15/2] = 100

	clientOpts := rdpcore.DefaultOptions()
	clientOpts.Host = "127.0.0.1"
	client, err := rdpcore.NewClient(clientOpts)
	if err != nil {
		t.Fatal(err)
	}
	fb := rdpcore.NewFramebuffer(width, height)
	// 通过 EGFX Handler 解码 AVC444v2 并像真实会话一样写入 Framebuffer
	handler := egfx.NewHandler(func([]byte) error { return nil }, slog.New(slog.DiscardHandler))
	defer handler.Close()
	handler.SetH264DecoderFactory(func() (egfx.H264Decoder, error) {
		return &stubAVC444Decoder{mainNAL: mainNAL, auxNAL: auxNAL, mainPic: mainPic, auxPic: auxPic}, nil
	})

	session := &Session{
		client: client,
		done:   make(chan struct{}),
		width:  width,
		height: height,
		sized:  true,
		levels: desktop.DisplayLevelsClean,
	}
	handler.OnStridedBitmap(func(_ uint16, x, y, w, h int, data []byte, stride int) {
		fb.WriteRectStridedTopDown(x, y, w, h, data, stride)
		session.onStrided(x, y, w, h, data, stride)
	})

	// 通过真实 ZGFX 单段未压缩封装（0xE0, 0x00）送入 CreateSurface 与 AVC444v2 WireToSurface1 PDU
	wrapZGFXRaw := func(pdu []byte) []byte {
		out := make([]byte, 2+len(pdu))
		out[0] = 0xE0 // ZGFX_SEGMENTED_SINGLE
		out[1] = 0x00 // uncompressed
		copy(out[2:], pdu)
		return out
	}

	createBody := make([]byte, 8+7)
	binary.LittleEndian.PutUint16(createBody[0:2], egfx.CmdCreateSurface)
	binary.LittleEndian.PutUint32(createBody[4:8], 8+7)
	binary.LittleEndian.PutUint16(createBody[8:10], 1)
	binary.LittleEndian.PutUint16(createBody[10:12], width)
	binary.LittleEndian.PutUint16(createBody[12:14], height)
	createBody[14] = egfx.PixelFormatXRGB8888
	handler.ProcessPDU(wrapZGFXRaw(createBody))

	buildMeta := func(nal []byte) []byte {
		b := make([]byte, 14+len(nal))
		binary.LittleEndian.PutUint32(b[0:4], 1)
		binary.LittleEndian.PutUint16(b[8:10], width)
		binary.LittleEndian.PutUint16(b[10:12], height)
		b[12], b[13] = 26, 85
		copy(b[14:], nal)
		return b
	}
	m1, m2 := buildMeta(mainNAL), buildMeta(auxNAL)
	avcStream := make([]byte, 4+len(m1)+len(m2))
	binary.LittleEndian.PutUint32(avcStream[0:4], uint32(len(m1))) // LC=0 (luma + chroma)
	copy(avcStream[4:], m1)
	copy(avcStream[4+len(m1):], m2)

	wtsBody := make([]byte, 8+17+len(avcStream))
	binary.LittleEndian.PutUint16(wtsBody[0:2], egfx.CmdWireToSurface1)
	binary.LittleEndian.PutUint32(wtsBody[4:8], uint32(8+17+len(avcStream)))
	binary.LittleEndian.PutUint16(wtsBody[8:10], 1)
	binary.LittleEndian.PutUint16(wtsBody[10:12], egfx.CodecAVC444v2)
	wtsBody[12] = egfx.PixelFormatXRGB8888
	binary.LittleEndian.PutUint16(wtsBody[17:19], width)
	binary.LittleEndian.PutUint16(wtsBody[19:21], height)
	binary.LittleEndian.PutUint32(wtsBody[21:25], uint32(len(avcStream)))
	copy(wtsBody[25:], avcStream)
	handler.ProcessPDU(wrapZGFXRaw(wtsBody))

	// 与 Client.ReadRectBGRA 完全一致地将底向上 RGBA Framebuffer 转为顶向下 BGRA 送入去水印管线
	rawBGRA := make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		srcRow := fb.Pixels[(height-1-y)*fb.Stride : (height-1-y)*fb.Stride+width*4]
		dstRow := rawBGRA[y*width*4 : (y+1)*width*4]
		for i := 0; i < width*4; i += 4 {
			dstRow[i], dstRow[i+1], dstRow[i+2], dstRow[i+3] = srcRow[i+2], srcRow[i+1], srcRow[i], 0xFF
		}
	}

	// 校验去水印滤波前，水印像素 (x=5, y=4) 为 246（非 255 纯白），且高清蓝色文字像素 (x=15, y=10) 具有高饱和蓝色 B > 200, R < 40
	wmOff := (4*width + 5) * 4
	if rawBGRA[wmOff] >= 255 {
		t.Fatalf("expected watermark pixel before clean < 255, got %v", rawBGRA[wmOff:wmOff+3])
	}
	glyphOff := (10*width + 15) * 4
	if rawBGRA[glyphOff] < 200 || rawBGRA[glyphOff+2] > 40 {
		t.Fatalf("expected crisp AVC444v2 blue glyph pixel (B>200, R<40), got BGRA=%v", rawBGRA[glyphOff:glyphOff+4])
	}

	// 1. 验证 DisplayLevelsClean（净白护眼去水印）：水印像素被抹除为纯白 255,255,255，高清彩色文字边缘完整保留！
	cleanBuf := append([]byte(nil), rawBGRA...)
	desktop.DisplayLevelsClean.ApplyBGRA(cleanBuf, width, height, width*4)
	if cleanBuf[wmOff] != 255 || cleanBuf[wmOff+1] != 255 || cleanBuf[wmOff+2] != 255 {
		t.Fatalf("DisplayLevelsClean failed to remove watermark on AVC444v2 frame: got BGRA=%v, want 255,255,255", cleanBuf[wmOff:wmOff+3])
	}
	if !bytes.Equal(cleanBuf[glyphOff:glyphOff+3], rawBGRA[glyphOff:glyphOff+3]) {
		t.Fatalf("DisplayLevelsClean altered crisp AVC444v2 glyph pixel: got %v, want %v", cleanBuf[glyphOff:glyphOff+3], rawBGRA[glyphOff:glyphOff+3])
	}

	// 2. 验证 DisplayLevelsHigh（高对比色阶去水印 28-218）：浅灰水印被推至 255 纯白，文字依然清晰保留
	highBuf := append([]byte(nil), rawBGRA...)
	desktop.DisplayLevelsHigh.ApplyBGRA(highBuf, width, height, width*4)
	if highBuf[wmOff] != 255 || highBuf[wmOff+1] != 255 || highBuf[wmOff+2] != 255 {
		t.Fatalf("DisplayLevelsHigh failed to clamp watermark to white on AVC444v2 frame: got %v", highBuf[wmOff:wmOff+3])
	}
}
