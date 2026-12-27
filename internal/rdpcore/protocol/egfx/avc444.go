// Adapted for pshell in 2026 under the Apache License, Version 2.0.

package egfx

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math"
	"runtime"
	"sync"
)

// avc444View 表示 AVC444 或 AVC444v2 更新中的一个 RFX_AVC420_BITMAP_STREAM 子帧（MS-RDPEGFX 2.2.4.5, 2.2.4.6）。
type avc444View struct {
	regions []H264Region
	nal     []byte
}

// avc444Views 保存解析出的主视图（亮度）与辅助视图（色度）：LC=0 同时包含两者，LC=1 仅主视图，LC=2 仅辅助视图。
type avc444Views struct {
	main, aux       avc444View
	hasMain, hasAux bool
}

// parseAVC444Views 解析 RFX_AVC444_BITMAP_STREAM 或 RFX_AVC444V2_BITMAP_STREAM 头部及其一至两个 AVC420 子帧。
func parseAVC444Views(data []byte) (avc444Views, error) {
	var views avc444Views
	if len(data) < 4 {
		return views, fmt.Errorf("AVC444 data too short: %d", len(data))
	}
	tmp := binary.LittleEndian.Uint32(data[0:4])
	cbAvc420First := int(tmp & 0x3FFFFFFF)
	lc := (tmp >> 30) & 0x03
	if lc == 3 {
		return views, fmt.Errorf("AVC444 invalid LC value 3")
	}
	rest := data[4:]

	parse := func(stream []byte) (avc444View, error) {
		regions, nal, err := parseAVC420Metablock(nil, stream)
		if err != nil {
			return avc444View{}, err
		}
		return avc444View{regions: regions, nal: nal}, nil
	}
	firstStream := func() ([]byte, error) {
		if cbAvc420First < 4 {
			return nil, fmt.Errorf("AVC444 cbAvc420EncodedBitstream1 too small: %d", cbAvc420First)
		}
		if len(rest) < cbAvc420First {
			return nil, fmt.Errorf("AVC444 first stream truncated: need %d, have %d", cbAvc420First, len(rest))
		}
		return rest[:cbAvc420First], nil
	}

	switch lc {
	case 0: // 同时携带主视图（亮度）与辅助视图（色度）
		first, err := firstStream()
		if err != nil {
			return views, err
		}
		main, err := parse(first)
		if err != nil {
			return views, fmt.Errorf("AVC444 luma metablock: %w", err)
		}
		aux, err := parse(rest[cbAvc420First:])
		if err != nil {
			return views, fmt.Errorf("AVC444 chroma metablock: %w", err)
		}
		views.main, views.aux = main, aux
		views.hasMain, views.hasAux = true, true
	case 1: // 仅主视图
		stream := rest
		if cbAvc420First >= 4 && cbAvc420First <= len(rest) {
			stream = rest[:cbAvc420First]
		}
		main, err := parse(stream)
		if err != nil {
			return views, fmt.Errorf("AVC444 luma-only metablock: %w", err)
		}
		views.main, views.hasMain = main, true
	case 2: // 仅辅助视图
		stream := rest
		if cbAvc420First >= 4 && cbAvc420First <= len(rest) {
			stream = rest[:cbAvc420First]
		}
		aux, err := parse(stream)
		if err != nil {
			return views, fmt.Errorf("AVC444 chroma-only metablock: %w", err)
		}
		views.aux, views.hasAux = aux, true
	}
	return views, nil
}

// frames 构造供外部透传回调使用的 H264Frame 列表，复制底层 NAL 数据以防下次 ZGFX 解压覆盖。
func (v avc444Views) frames(surfID uint16, v2 bool, left, top, right, bottom int) []*H264Frame {
	var frames []*H264Frame
	add := func(mode byte, view avc444View) {
		nal := make([]byte, len(view.nal))
		copy(nal, view.nal)
		frames = append(frames, &H264Frame{
			SurfaceID: surfID, CodecMode: mode, AVC444v2: v2,
			Left: left, Top: top, Right: right, Bottom: bottom,
			Regions: view.regions, NALData: nal,
		})
	}
	if v.hasMain {
		add(1, v.main)
	}
	if v.hasAux {
		add(2, v.aux)
	}
	return frames
}

// handleAVC444 处理携带 AVC444 / AVC444v2 码流的 WireToSurface1 PDU：
// 当配置了内置 H.264 解码器时，将两个 YUV 4:2:0 视图合并为表面的 YUV 4:4:4 画面并转换为 RGBA 写入表面；
// 否则按原样转发给 OnH264Frame 透传回调。
func (h *Handler) handleAVC444(surfID uint16, codecID uint16, left, top, right, bottom int, bitmapData []byte) {
	v2 := codecID == CodecAVC444v2
	if h.h264Factory != nil {
		views, err := parseAVC444Views(bitmapData)
		if err != nil {
			h.log.LogAttrs(context.Background(), slog.LevelError, "AVC444 parse error", slog.Any("err", err))
			return
		}
		h.decodeAVC444(surfID, v2, avcRect{left, top, right, bottom}, views)
		return
	}
	if h.onH264Frame == nil {
		h.log.LogAttrs(context.Background(), slog.LevelWarn, "AVC444 data but no H.264 callback set")
		return
	}
	views, err := parseAVC444Views(bitmapData)
	if err != nil {
		h.log.LogAttrs(context.Background(), slog.LevelError, "AVC444 parse error", slog.Any("err", err))
		return
	}
	frames := views.frames(surfID, v2, left, top, right, bottom)
	origin := h.outputMap[surfID]
	for _, f := range frames {
		f.OutputOriginX = origin[0]
		f.OutputOriginY = origin[1]
		h.log.LogAttrs(context.Background(), slog.LevelDebug, "AVC444 frame",
			slog.Int("codecMode", int(f.CodecMode)),
			slog.Bool("v2", f.AVC444v2),
			slog.Int("nalLen", len(f.NALData)),
			slog.Int("regions", len(f.Regions)))
	}
	if h.inFrame {
		h.frameH264 = append(h.frameH264, frames...)
	} else {
		for _, f := range frames {
			h.onH264Frame(f)
		}
	}
}

// decodeAVC444 使用该表面的 H.264 解码器解码 AVC444 视图，合并进表面 YUV 4:4:4 画面并将更新矩形渲染为 RGBA。
func (h *Handler) decodeAVC444(surfID uint16, v2 bool, dest avcRect, views avc444Views) {
	surf := h.surfaces[surfID]
	if surf == nil {
		return
	}
	h.h264Mu.Lock()
	defer h.h264Mu.Unlock()
	if h.h264Closed {
		return
	}

	dec := h.h264Decoder(surfID)
	if dec == nil {
		return
	}

	frame := h.avc444Frames[surfID]
	if !views.hasMain && (frame == nil || !frame.hasPicture) {
		h.log.LogAttrs(context.Background(), slog.LevelDebug, "AVC444 chroma update without a luma picture",
			slog.Int("surfaceId", int(surfID)))
		return
	}
	if frame == nil {
		need := yuv444FrameBytes(int(surf.Width), int(surf.Height))
		if need <= 0 || need > int64(math.MaxInt) || !h.fitsSurfaceBytes(int(need)) {
			h.log.LogAttrs(context.Background(), slog.LevelWarn, "surface exceeds the client's surface budget, dropping AVC444 picture",
				slog.Int("surfaceId", int(surfID)), slog.Int("width", int(surf.Width)), slog.Int("height", int(surf.Height)),
				slog.Int64("bytes", need), slog.Int("budget", maxSurfaceBytes))
			return
		}
		frame = newYUV444Frame(int(surf.Width), int(surf.Height))
		if h.avc444Frames == nil {
			h.avc444Frames = make(map[uint16]*yuv444Frame)
		}
		h.avc444Frames[surfID] = frame
		h.surfaceBytes += int(need)
	}

	fail := func(event string, err error) {
		h.log.LogAttrs(context.Background(), slog.LevelError, event,
			slog.Int("surfaceId", int(surfID)), slog.Any("err", err))
		// 码流异常时丢弃当前解码器与合成帧，待下一个 IDR 关键帧重建。
		h.dropH264Decoder(surfID)
		h.releaseAVC444Locked(surfID)
	}

	// 依次解码主视图与辅助视图，使两个子流在同一解码器中保持帧边界对齐。
	var mainPic, auxPic H264YUV420
	var mainOK, auxOK bool
	if views.hasMain {
		pic, ok, err := dec.DecodeYUV420(views.main.nal)
		if err != nil {
			fail("AVC444 H.264 decode error", err)
			return
		}
		if ok && (pic.Width <= 0 || pic.Height <= 0 || len(pic.Y) == 0 || len(pic.UV) == 0) {
			h.log.LogAttrs(context.Background(), slog.LevelError, "AVC444 main view has no usable picture",
				slog.Int("surfaceId", int(surfID)), slog.Int("width", pic.Width), slog.Int("height", pic.Height))
			ok = false
		}
		if ok {
			mainPic, mainOK = pic, true
		} else {
			h.log.LogAttrs(context.Background(), slog.LevelDebug, "AVC444 main view produced no picture yet",
				slog.Int("surfaceId", int(surfID)))
		}
	}
	if views.hasAux {
		pic, ok, err := dec.DecodeYUV420(views.aux.nal)
		if err != nil {
			fail("AVC444 H.264 decode error", err)
			return
		}
		if ok && (pic.Width <= 0 || pic.Height <= 0 || len(pic.Y) == 0 || len(pic.UV) == 0) {
			h.log.LogAttrs(context.Background(), slog.LevelError, "AVC444 auxiliary view has no usable picture",
				slog.Int("surfaceId", int(surfID)), slog.Int("width", pic.Width), slog.Int("height", pic.Height))
			ok = false
		}
		if ok {
			auxPic, auxOK = pic, true
		} else {
			h.log.LogAttrs(context.Background(), slog.LevelDebug, "AVC444 auxiliary view produced no picture yet",
				slog.Int("surfaceId", int(surfID)))
		}
	}
	if views.hasMain {
		if !mainOK {
			return
		}
		if auxOK && (auxPic.Width != mainPic.Width || auxPic.Height != mainPic.Height) {
			fail("AVC444 views differ in size", fmt.Errorf("main %dx%d, auxiliary %dx%d", mainPic.Width, mainPic.Height, auxPic.Width, auxPic.Height))
			return
		}
	} else if views.hasAux && !auxOK {
		return
	}

	originX, originY := 0, 0
	if mainOK {
		originX, originY = avc444Origin(mainPic, dest)
		frame.applyMainView(avc444Picture{pic: mainPic, originX: originX, originY: originY}, views.main.regions, dest)
		frame.hasPicture = true
	}
	if views.hasAux && auxOK {
		auxOriginX, auxOriginY := avc444Origin(auxPic, dest)
		if !views.hasMain {
			originX, originY = auxOriginX, auxOriginY
		}
		frame.applyAuxiliaryView(v2, avc444Picture{pic: auxPic, originX: auxOriginX, originY: auxOriginY}, views.aux.regions, dest)
	}

	// 计算主视图与辅助视图更新矩形的并集并渲染到表面 Data，随后走统一的 notifyBitmap 脏区投递管线。
	var paintedBuf [8]avcRect
	painted := paintedBuf[:0]
	addRects := func(regions []H264Region) {
		for _, r := range regions {
			rect := intersectAvc(dest, avcRect{int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)})
			if rect.empty() {
				continue
			}
			dup := false
			for _, p := range painted {
				if p == rect {
					dup = true
					break
				}
			}
			if !dup {
				painted = append(painted, rect)
			}
		}
	}
	if views.hasMain {
		addRects(views.main.regions)
	}
	if views.hasAux && auxOK {
		addRects(views.aux.regions)
	}
	dstStride := int(surf.Width) * 4
	for _, rect := range painted {
		frame.renderRGBA(surf.Data, dstStride, rect, originX, originY)
		h.notifyBitmap(surfID, rect.left, rect.top, rect.right-rect.left, rect.bottom-rect.top)
	}
}

// avc444Origin 计算解码画面映射到表面的起始偏移：覆盖到目标矩形右/下边界的画面采用表面全局坐标，否则采用局部坐标。
func avc444Origin(pic H264YUV420, dest avcRect) (originX, originY int) {
	if pic.Width < dest.right || pic.Height < dest.bottom {
		return dest.left, dest.top
	}
	return 0, 0
}

type avc444Picture struct {
	pic              H264YUV420
	originX, originY int
}

func (p avc444Picture) lumaAtPicture(px, py int) (byte, bool) {
	if px < 0 || py < 0 || px >= p.pic.YStride || p.pic.YStride <= 0 {
		return 0, false
	}
	off := py*p.pic.YStride + px
	if off < 0 || off >= len(p.pic.Y) {
		return 0, false
	}
	return p.pic.Y[off], true
}

func (p avc444Picture) planarUV(cx, cy int) (u, v byte, ok bool) {
	if cx < 0 || cy < 0 || p.pic.UVStride <= 0 {
		return 0, 0, false
	}
	if cx*2+1 >= p.pic.UVStride {
		return 0, 0, false
	}
	off := cy*p.pic.UVStride + cx*2
	if off < 0 || off+1 >= len(p.pic.UV) {
		return 0, 0, false
	}
	return p.pic.UV[off], p.pic.UV[off+1], true
}

// yuv444Frame 保存单个表面的合成 YUV 4:4:4 画面，跨单亮度或单色度增量帧保留。
type yuv444Frame struct {
	width, height int
	stride, rows  int
	y, u, v       []byte
	hasPicture    bool
}

func yuv444FrameBytes(width, height int) int64 {
	if width <= 0 || height <= 0 {
		return 0
	}
	stride := (width + 1 + 15) &^ 15
	rows := (height + 1 + 15) &^ 15
	return int64(stride) * int64(rows) * 3
}

func newYUV444Frame(width, height int) *yuv444Frame {
	stride := (width + 1 + 15) &^ 15
	rows := (height + 1 + 15) &^ 15
	plane := stride * rows
	buf := make([]byte, plane*3)
	f := &yuv444Frame{
		width: width, height: height,
		stride: stride, rows: rows,
		y: buf[:plane],
		u: buf[plane : plane*2],
		v: buf[plane*2 : plane*3],
	}
	for i := range f.u {
		f.u[i] = 128
		f.v[i] = 128
	}
	return f
}

func (f *yuv444Frame) allocatedBytes() int {
	return len(f.y) + len(f.u) + len(f.v)
}

func (f *yuv444Frame) setChroma(sx, sy int, u, v byte) {
	if sx < 0 || sy < 0 || sx >= f.stride || sy >= f.rows {
		return
	}
	off := sy*f.stride + sx
	f.u[off], f.v[off] = u, v
}

func (f *yuv444Frame) fillChromaBlock(sx, sy int, u, v byte) {
	for dy := 0; dy < 2; dy++ {
		for dx := 0; dx < 2; dx++ {
			f.setChroma(sx+dx, sy+dy, u, v)
		}
	}
}

// applyMainView 按 MS-RDPEGFX 3.3.8.3.2 (B1-B3) 将主视图亮度与 2x2 下采样色度写入合成帧。
func (f *yuv444Frame) applyMainView(p avc444Picture, regions []H264Region, dest avcRect) {
	maxCx, maxCy := (p.pic.Width+1)/2, (p.pic.Height+1)/2
	for _, r := range regions {
		rect := intersectAvc(dest, avcRect{int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)})
		if rect.empty() {
			continue
		}
		pl, pt := rect.left-p.originX, rect.top-p.originY
		pr, pb := rect.right-p.originX, rect.bottom-p.originY
		pl, pt = max(pl, 0), max(pt, 0)
		pr, pb = min(pr, p.pic.Width), min(pb, p.pic.Height)
		if pl >= pr || pt >= pb {
			continue
		}
		for py := pt; py < pb; py++ {
			sy := py + p.originY
			if sy < 0 || sy >= f.rows {
				continue
			}
			for px := pl; px < pr; px++ {
				sx := px + p.originX
				if sx < 0 || sx >= f.stride {
					continue
				}
				if y, ok := p.lumaAtPicture(px, py); ok {
					f.y[sy*f.stride+sx] = y
				}
			}
		}
		cpl, cpt := pl&^1, pt&^1
		cpr, cpb := (pr+1)&^1, (pb+1)&^1
		for by := cpt / 2; by < cpb/2; by++ {
			if by < 0 || by >= maxCy {
				continue
			}
			for bx := cpl / 2; bx < cpr/2; bx++ {
				if bx < 0 || bx >= maxCx {
					continue
				}
				u, v, ok := p.planarUV(bx, by)
				if !ok {
					continue
				}
				f.fillChromaBlock(p.originX+2*bx, p.originY+2*by, u, v)
			}
		}
	}
}

// applyAuxiliaryView 按 MS-RDPEGFX 3.3.8.3.2（AVC444 v1）或 3.3.8.3.3（AVC444v2）补齐全色度采样点。
func (f *yuv444Frame) applyAuxiliaryView(v2 bool, p avc444Picture, regions []H264Region, dest avcRect) {
	for _, r := range regions {
		rect := intersectAvc(dest, avcRect{int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)})
		if rect.empty() {
			continue
		}
		pl, pt := rect.left-p.originX, rect.top-p.originY
		pr, pb := rect.right-p.originX, rect.bottom-p.originY
		pl, pt = max(pl, 0), max(pt, 0)
		pr, pb = min(pr, p.pic.Width), min(pb, p.pic.Height)
		if pl >= pr || pt >= pb {
			continue
		}
		pl, pt = pl&^1, pt&^1
		pr, pb = (pr+1)&^1, (pb+1)&^1
		if !v2 {
			for py := pt; py < pb; py++ {
				sy := py + p.originY
				if sy < 0 || sy >= f.rows {
					continue
				}
				if py&1 == 1 {
					uRow := py - py%16 + (py%16)/2
					vRow := uRow + 8
					for px := pl; px < pr; px++ {
						u, okU := p.lumaAtPicture(px, uRow)
						v, okV := p.lumaAtPicture(px, vRow)
						if okU && okV {
							f.setChroma(px+p.originX, sy, u, v)
						}
					}
				} else {
					for px := pl; px < pr; px++ {
						if px&1 == 0 {
							continue
						}
						u, v, ok := p.planarUV(px/2, py/2)
						if ok {
							f.setChroma(px+p.originX, sy, u, v)
						}
					}
				}
			}
			continue
		}
		// AVC444v2 采用向上 32 像素对齐的编码宽度布局辅助色度采样（MS-RDPEGFX 3.3.8.3.3）。
		width := (p.pic.Width + 31) &^ 31
		half, quarter := width/2, width/4
		for py := pt; py < pb; py++ {
			sy := py + p.originY
			if sy < 0 || sy >= f.rows {
				continue
			}
			for px := pl; px < pr; px++ {
				var u, v byte
				var ok bool
				switch {
				case px&1 == 1:
					k := px / 2
					u, ok = p.lumaAtPicture(k, py)
					if ok {
						v, ok = p.lumaAtPicture(half+k, py)
					}
				case py&1 == 1:
					group := px / 4
					cy := py / 2
					if px%4 == 0 {
						u, ok = p.planarU(group, cy)
						if ok {
							v, ok = p.planarU(quarter+group, cy)
						}
					} else {
						u, ok = p.planarV(group, cy)
						if ok {
							v, ok = p.planarV(quarter+group, cy)
						}
					}
				default:
					continue
				}
				if ok {
					f.setChroma(px+p.originX, sy, u, v)
				}
			}
		}
	}
}

func (p avc444Picture) planarU(cx, cy int) (byte, bool) {
	u, _, ok := p.planarUV(cx, cy)
	return u, ok
}

func (p avc444Picture) planarV(cx, cy int) (byte, bool) {
	_, v, ok := p.planarUV(cx, cy)
	return v, ok
}

// reverseFilter 按 MS-RDPEGFX 3.3.8.3.2 反向恢复偶数行列的色度采样点，低于 30 的差异视为量化噪声保留均值。
func reverseFilter(avg, right, below, diagonal byte) byte {
	reversed := 4*int(avg) - int(right) - int(below) - int(diagonal)
	if reversed < 0 {
		reversed = 0
	} else if reversed > 255 {
		reversed = 255
	}
	diff := reversed - int(avg)
	if diff < 0 {
		diff = -diff
	}
	if diff < 30 {
		return avg
	}
	return byte(reversed)
}

func clampChannel(v int) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// renderRGBA 使用全色阶 BT.709 矩阵与反向色度滤波将合成 YUV 4:4:4 矩形渲染为 RGBA（MS-RDPEGFX 3.3.8.3.1）。
func (f *yuv444Frame) renderRGBA(dst []byte, dstStride int, rect avcRect, originX, originY int) {
	rect.left, rect.top = max(0, rect.left), max(0, rect.top)
	rect.right, rect.bottom = min(rect.right, f.width), min(rect.bottom, f.height)
	w, h := rect.right-rect.left, rect.bottom-rect.top
	if w <= 0 || h <= 0 {
		return
	}
	// Independent destination rows read a shared immutable padded picture.
	// Keep small dirty rectangles on the calling goroutine, like planar tiles.
	workers := min(8, runtime.GOMAXPROCS(0), h)
	if w*h < 1<<20 || workers < 2 {
		f.renderRows(dst, dstStride, rect, originX, originY)
		return
	}
	var group sync.WaitGroup
	step := (h + workers - 1) / workers
	for top := rect.top; top < rect.bottom; top += step {
		part := rect
		part.top, part.bottom = top, min(top+step, rect.bottom)
		if part.bottom == rect.bottom {
			f.renderRows(dst, dstStride, part, originX, originY)
			break
		}
		group.Go(func() { f.renderRows(dst, dstStride, part, originX, originY) })
	}
	group.Wait()
}

func (f *yuv444Frame) renderRows(dst []byte, dstStride int, rect avcRect, originX, originY int) {
	for sy := rect.top; sy < rect.bottom; sy++ {
		row, drow := sy*f.stride, sy*dstStride
		filter := (sy-originY)&1 == 0
		for sx := rect.left; sx < rect.right; sx++ {
			off := row + sx
			y := int(f.y[off])
			u, v := f.u[off], f.v[off]
			// The coded frame includes a one-pixel border even on odd edges.
			if filter && (sx-originX)&1 == 0 {
				u = reverseFilter(u, f.u[off+1], f.u[off+f.stride], f.u[off+f.stride+1])
				v = reverseFilter(v, f.v[off+1], f.v[off+f.stride], f.v[off+f.stride+1])
			}
			uu, vv := int(u)-128, int(v)-128
			d := drow + sx*4
			dst[d] = clampChannel((256*y + 403*vv) >> 8)
			dst[d+1] = clampChannel((256*y - 48*uu - 120*vv) >> 8)
			dst[d+2] = clampChannel((256*y + 475*uu) >> 8)
			dst[d+3] = 255
		}
	}
}
