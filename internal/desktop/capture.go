// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package desktop

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"math"
)

// 默认截屏长边上限与 JPEG 压缩质量。
const (
	DefaultScreenshotMaxEdge     = 1280
	MinScreenshotMaxEdge         = 640
	MaxScreenshotMaxEdge         = 2560
	DefaultScreenshotJPEGQuality = 80
)

// ErrNoScreen 表示远程桌面尚未就绪或尚未收到首帧画面。
var ErrNoScreen = errors.New("desktop: remote screen is not ready")

// ScreenCapturer 表示支持直接读取当前完整远程桌面帧缓冲像素的会话。
type ScreenCapturer interface {
	Session
	// CaptureScreen 返回当前远程桌面的真实像素宽高及紧密排列的 BGRA 像素副本。
	CaptureScreen() (width, height int, bgra []byte, err error)
}

// ScratchCapturer can reuse the caller's pixel buffer between screenshots.
type ScratchCapturer interface {
	CaptureScreenInto(scratch []byte) (width, height int, bgra []byte, err error)
}

// PictureChangeSource provides a signal for the next change to the framebuffer.
type PictureChangeSource interface {
	NextPictureChange() <-chan struct{}
}

// Screenshot 保存编码后的远程桌面截图及其在缩放前后的尺寸元数据。
type Screenshot struct {
	JPEG          []byte
	ImageWidth    int
	ImageHeight   int
	DesktopWidth  int
	DesktopHeight int
}

// ScaledDimensions 计算将 width x height 画面按长边不超过 maxEdge 等比缩小后的尺寸。
func ScaledDimensions(width, height, maxEdge int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	if maxEdge <= 0 {
		maxEdge = DefaultScreenshotMaxEdge
	}
	longest := max(width, height)
	if longest <= maxEdge {
		return width, height
	}
	scale := float64(maxEdge) / float64(longest)
	outW := max(int(math.Round(float64(width)*scale)), 1)
	outH := max(int(math.Round(float64(height)*scale)), 1)
	return outW, outH
}

// EncodeScreenshotJPEG 将紧密排列的 BGRA 远程桌面帧等比缩放到 maxEdge 内并编码为 JPEG。
func EncodeScreenshotJPEG(width, height int, bgra []byte, maxEdge, quality int) (Screenshot, error) {
	if width <= 0 || height <= 0 || len(bgra) < width*height*4 {
		return Screenshot{}, ErrNoScreen
	}
	if maxEdge <= 0 {
		maxEdge = DefaultScreenshotMaxEdge
	}
	if quality <= 0 || quality > 100 {
		quality = DefaultScreenshotJPEGQuality
	}
	imgW, imgH := ScaledDimensions(width, height, maxEdge)
	rgba := scaleBGRAToRGBA(bgra, width, height, imgW, imgH)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: quality}); err != nil {
		return Screenshot{}, err
	}
	return Screenshot{
		JPEG:          buf.Bytes(),
		ImageWidth:    imgW,
		ImageHeight:   imgH,
		DesktopWidth:  width,
		DesktopHeight: height,
	}, nil
}

// ScalePointToDesktop 将模型基于截图像素尺寸 (imageWidth x imageHeight) 的坐标映射回真实远程桌面像素坐标。
func ScalePointToDesktop(x, y, imageWidth, imageHeight, desktopWidth, desktopHeight int) (int, int) {
	if desktopWidth <= 0 || desktopHeight <= 0 {
		return max(x, 0), max(y, 0)
	}
	clamp := func(v, limit int) int {
		return min(max(v, 0), max(limit-1, 0))
	}
	if imageWidth <= 0 || imageHeight <= 0 || (imageWidth == desktopWidth && imageHeight == desktopHeight) {
		return clamp(x, desktopWidth), clamp(y, desktopHeight)
	}
	cx := min(max(x, 0), imageWidth-1)
	cy := min(max(y, 0), imageHeight-1)
	rx := int(math.Floor((float64(cx) + 0.5) * float64(desktopWidth) / float64(imageWidth)))
	ry := int(math.Floor((float64(cy) + 0.5) * float64(desktopHeight) / float64(imageHeight)))
	return clamp(rx, desktopWidth), clamp(ry, desktopHeight)
}

// scaleBGRAToRGBA 将源 BGRA 像素缓冲转换为目标尺寸的 RGBA 图像，缩小时采用盒式区域均值抗锯齿采样以保留文字清晰度。
func scaleBGRAToRGBA(bgra []byte, srcW, srcH, dstW, dstH int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	out := dst.Pix
	if srcW == dstW && srcH == dstH {
		for i := 0; i < srcW*srcH*4; i += 4 {
			out[i] = bgra[i+2]
			out[i+1] = bgra[i+1]
			out[i+2] = bgra[i]
			out[i+3] = 255
		}
		return dst
	}
	for dy := 0; dy < dstH; dy++ {
		y0 := dy * srcH / dstH
		y1 := max((dy+1)*srcH/dstH, y0+1)
		if y1 > srcH {
			y1 = srcH
		}
		for dx := 0; dx < dstW; dx++ {
			x0 := dx * srcW / dstW
			x1 := max((dx+1)*srcW/dstW, x0+1)
			if x1 > srcW {
				x1 = srcW
			}
			var sumR, sumG, sumB, count int
			for sy := y0; sy < y1; sy++ {
				rowOffset := sy * srcW * 4
				for sx := x0; sx < x1; sx++ {
					at := rowOffset + sx*4
					sumB += int(bgra[at])
					sumG += int(bgra[at+1])
					sumR += int(bgra[at+2])
					count++
				}
			}
			di := (dy*dstW + dx) * 4
			out[di] = byte((sumR + count/2) / count)
			out[di+1] = byte((sumG + count/2) / count)
			out[di+2] = byte((sumB + count/2) / count)
			out[di+3] = 255
		}
	}
	return dst
}
