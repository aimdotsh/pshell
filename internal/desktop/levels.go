// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package desktop

import "sync"

// DisplayLevels 定义远程桌面客户端本地渲染时的显示色阶范围与保边表面净色模式。
// 支持全色阶（0-255）、原色保边表面净色平滑，以及标准广播视频色阶（16-235）等曲线，
// 在客户端渲染与截屏导出阶段实时完成处理，不修改远端服务器画面。
type DisplayLevels string

const (
	// DisplayLevelsFull 保持 0-255 原始全色阶无损输出。
	DisplayLevelsFull DisplayLevels = ""
	// DisplayLevelsClean 原色保边表面净色（不改变整体冷暖与明暗，仅平滑 UI 平坦底板上的微弱色差噪点）。
	DisplayLevelsClean DisplayLevels = "clean"
	// DisplayLevelsSoft 柔和对比度增强（10-242）。
	DisplayLevelsSoft DisplayLevels = "soft"
	// DisplayLevelsStudio 标准视频/演播室色阶（16-235，叠加保边表面净色）。
	DisplayLevelsStudio DisplayLevels = "studio"
	// DisplayLevelsHigh 高对比度色阶拉伸（28-218，叠加保边表面净色）。
	DisplayLevelsHigh DisplayLevels = "high"

	// SurfaceCleanMargin 是局部脏矩形刷新时向外扩展读取的邻域边距，确保小区域重绘与整屏净色结果一致无接缝。
	SurfaceCleanMargin = 28
)

// Valid 判断显示色阶范围枚举值是否合法。
func (levels DisplayLevels) Valid() bool {
	switch levels {
	case DisplayLevelsFull, DisplayLevelsClean, DisplayLevelsSoft, DisplayLevelsStudio, DisplayLevelsHigh:
		return true
	}
	return false
}

// UsesSurfaceClean 判断当前模式是否启用空间保边平坦表面净色滤波。
func (levels DisplayLevels) UsesSurfaceClean() bool {
	switch levels {
	case DisplayLevelsClean, DisplayLevelsStudio, DisplayLevelsHigh:
		return true
	}
	return false
}

// LevelsAdjuster 表示支持在不断开连接的情况下实时切换本地显示色阶模式的会话。
type LevelsAdjuster interface {
	Session
	SetDisplayLevels(levels DisplayLevels)
}

var (
	lutSoft   = buildLevelsLUT(10, 242)
	lutStudio = buildLevelsLUT(16, 235)
	lutHigh   = buildLevelsLUT(28, 218)

	surfaceCleanPool = sync.Pool{
		New: func() any {
			buf := make([]byte, 0, 256*1024)
			return &buf
		},
	}
)

// buildLevelsLUT 预计算线性黑位/白位钳位拉伸查找表，运行期查表零堆内存分配。
func buildLevelsLUT(black, white int) [256]byte {
	var table [256]byte
	span := white - black
	if span <= 0 {
		return table
	}
	for value := 0; value < 256; value++ {
		switch {
		case value <= black:
			table[value] = 0
		case value >= white:
			table[value] = 255
		default:
			scaled := ((value-black)*255 + span/2) / span
			if scaled < 0 {
				scaled = 0
			} else if scaled > 255 {
				scaled = 255
			}
			table[value] = byte(scaled)
		}
	}
	return table
}

func (levels DisplayLevels) lut() (*[256]byte, bool) {
	switch levels {
	case DisplayLevelsSoft:
		return &lutSoft, true
	case DisplayLevelsStudio:
		return &lutStudio, true
	case DisplayLevelsHigh:
		return &lutHigh, true
	default:
		return nil, false
	}
}

// ApplyBGRA 原位对 BGRA 像素矩形应用保边表面净色与显示色阶查找表，Alpha 通道保持不变。
func (levels DisplayLevels) ApplyBGRA(pix []byte, width, height, stride int) {
	if levels == DisplayLevelsFull || width <= 0 || height <= 0 || stride < width*4 {
		return
	}
	if len(pix) < (height-1)*stride+width*4 {
		return
	}
	if levels.UsesSurfaceClean() && (width >= 3 || height >= 3) {
		cleanSurfaceBGRA(pix, width, height, stride)
	}
	table, ok := levels.lut()
	if !ok {
		return
	}
	rowBytes := width * 4
	for row := 0; row < height; row++ {
		line := pix[row*stride : row*stride+rowBytes]
		for i := 0; i < len(line); i += 4 {
			line[i] = table[line[i]]
			line[i+1] = table[line[i+1]]
			line[i+2] = table[line[i+2]]
		}
	}
}

func absDiffByte(a, b byte) int {
	if a >= b {
		return int(a - b)
	}
	return int(b - a)
}

func maxDiffBGR(b0, g0, r0, b1, g1, r1 byte) int {
	d := absDiffByte(b0, b1)
	if dg := absDiffByte(g0, g1); dg > d {
		d = dg
	}
	if dr := absDiffByte(r0, r1); dr > d {
		d = dr
	}
	return d
}

func weightedLuma(b, g, r byte) int {
	return int(r)*2 + int(g)*4 + int(b)
}

func bytesEqualRGBRow(a, b []byte) bool {
	return string(a) == string(b)
}

// cleanSurfaceBGRA 执行两遍保边扫描线表面净色滤波：
// 沿水平行与垂直列进行阶跃阻断搜索，一旦遇到控件边框、1px 高光线、图标或文字边缘立即停止，
// 仅将平坦 UI 底板（包括浅灰菜单栏、标签栏、暖色编辑区与纯白窗口）上的微弱暗化杂色还原为所属局部底板原色。
func cleanSurfaceBGRA(pix []byte, width, height, stride int) {
	const (
		horizRadius = 14
		horizStep   = 14
		horizTotal  = 18

		vertRadius = 8
		vertStep   = 10
		vertTotal  = 15
	)

	rowBytes := width * 4
	totalBytes := height * rowBytes
	pooled := surfaceCleanPool.Get().(*[]byte)
	scratch := *pooled
	if cap(scratch) < totalBytes {
		scratch = make([]byte, totalBytes)
	} else {
		scratch = scratch[:totalBytes]
	}
	defer func() {
		*pooled = scratch[:0]
		surfaceCleanPool.Put(pooled)
	}()

	for pass := 0; pass < 2; pass++ {
		// 1. 水平扫描线保边双向包络（pix -> scratch）
		if width >= 2 {
			for y := 0; y < height; y++ {
				srcLine := pix[y*stride : y*stride+rowBytes]
				dstLine := scratch[y*rowBytes : (y+1)*rowBytes]
				for x := 0; x < width; x++ {
					off := x * 4
					pb, pg, pr, pa := srcLine[off], srcLine[off+1], srcLine[off+2], srcLine[off+3]

					// 平坦游程块级快速拷贝：若左侧 horizRadius 已为同色，向右探测连续同色区段并整块复制安全内部段
					if x >= horizRadius && x+horizRadius+2 < width &&
						pb == srcLine[off-4] && pg == srcLine[off-3] && pr == srcLine[off-2] &&
						pb == srcLine[(x-horizRadius)*4] && pg == srcLine[(x-horizRadius)*4+1] && pr == srcLine[(x-horizRadius)*4+2] &&
						pb == srcLine[off+4] && pg == srcLine[off+5] && pr == srcLine[off+6] {
						runEnd := x + 1
						for runEnd+1 < width {
							rOff := (runEnd + 1) * 4
							if srcLine[rOff] != pb || srcLine[rOff+1] != pg || srcLine[rOff+2] != pr {
								break
							}
							runEnd++
						}
						if safeEnd := runEnd - horizRadius; safeEnd > x {
							copy(dstLine[off:(safeEnd+1)*4], srcLine[off:(safeEnd+1)*4])
							x = safeEnd
							continue
						}
					}
					if x > 0 && x+1 < width &&
						pb == srcLine[off-4] && pg == srcLine[off-3] && pr == srcLine[off-2] &&
						pb == srcLine[off+4] && pg == srcLine[off+5] && pr == srcLine[off+6] {
						farL := max(0, x-horizRadius) * 4
						farR := min(width-1, x+horizRadius) * 4
						if pb == srcLine[farL] && pg == srcLine[farL+1] && pr == srcLine[farL+2] &&
							pb == srcLine[farR] && pg == srcLine[farR+1] && pr == srcLine[farR+2] {
							dstLine[off], dstLine[off+1], dstLine[off+2], dstLine[off+3] = pb, pg, pr, pa
							continue
						}
					}

					bestB, bestG, bestR := pb, pg, pr
					bestLuma := weightedLuma(pb, pg, pr)

					// 向左保边扫描
					prevB, prevG, prevR := pb, pg, pr
					limitL := min(horizRadius, x)
					for d := 1; d <= limitL; d++ {
						qOff := (x - d) * 4
						qb, qg, qr := srcLine[qOff], srcLine[qOff+1], srcLine[qOff+2]
						if maxDiffBGR(qb, qg, qr, prevB, prevG, prevR) > horizStep ||
							maxDiffBGR(qb, qg, qr, pb, pg, pr) > horizTotal {
							break
						}
						if lu := weightedLuma(qb, qg, qr); lu > bestLuma {
							bestLuma = lu
							bestB, bestG, bestR = qb, qg, qr
						}
						prevB, prevG, prevR = qb, qg, qr
					}

					// 向右保边扫描
					prevB, prevG, prevR = pb, pg, pr
					limitR := min(horizRadius, width-1-x)
					for d := 1; d <= limitR; d++ {
						qOff := (x + d) * 4
						qb, qg, qr := srcLine[qOff], srcLine[qOff+1], srcLine[qOff+2]
						if maxDiffBGR(qb, qg, qr, prevB, prevG, prevR) > horizStep ||
							maxDiffBGR(qb, qg, qr, pb, pg, pr) > horizTotal {
							break
						}
						if lu := weightedLuma(qb, qg, qr); lu > bestLuma {
							bestLuma = lu
							bestB, bestG, bestR = qb, qg, qr
						}
						prevB, prevG, prevR = qb, qg, qr
					}

					dstLine[off], dstLine[off+1], dstLine[off+2], dstLine[off+3] = bestB, bestG, bestR, pa
				}
			}
		} else {
			for y := 0; y < height; y++ {
				copy(scratch[y*rowBytes:(y+1)*rowBytes], pix[y*stride:y*stride+rowBytes])
			}
		}

		// 2. 垂直方向微幅保边包络（scratch -> pix），消除纯水平方向笔画残余且不跨水平分割线
		if height >= 2 {
			for y := 0; y < height; y++ {
				srcRow := scratch[y*rowBytes : (y+1)*rowBytes]
				dstRow := pix[y*stride : y*stride+rowBytes]
				// 若当前行与上下紧邻行及 ±vertRadius 行完全一致，整行直接原样写回
				if y >= vertRadius && y+vertRadius < height &&
					bytesEqualRGBRow(srcRow, scratch[(y-1)*rowBytes:y*rowBytes]) &&
					bytesEqualRGBRow(srcRow, scratch[(y+1)*rowBytes:(y+2)*rowBytes]) &&
					bytesEqualRGBRow(srcRow, scratch[(y-vertRadius)*rowBytes:(y-vertRadius+1)*rowBytes]) &&
					bytesEqualRGBRow(srcRow, scratch[(y+vertRadius)*rowBytes:(y+vertRadius+1)*rowBytes]) {
					copy(dstRow, srcRow)
					continue
				}
				limitU := min(vertRadius, y)
				limitD := min(vertRadius, height-1-y)
				for x := 0; x < width; x++ {
					off := x * 4
					pb, pg, pr, pa := srcRow[off], srcRow[off+1], srcRow[off+2], srcRow[off+3]

					if y > 0 && y+1 < height {
						upOff := (y-1)*rowBytes + off
						dnOff := (y+1)*rowBytes + off
						if pb == scratch[upOff] && pg == scratch[upOff+1] && pr == scratch[upOff+2] &&
							pb == scratch[dnOff] && pg == scratch[dnOff+1] && pr == scratch[dnOff+2] {
							farU := max(0, y-vertRadius)*rowBytes + off
							farD := min(height-1, y+vertRadius)*rowBytes + off
							if pb == scratch[farU] && pg == scratch[farU+1] && pr == scratch[farU+2] &&
								pb == scratch[farD] && pg == scratch[farD+1] && pr == scratch[farD+2] {
								dstRow[off], dstRow[off+1], dstRow[off+2], dstRow[off+3] = pb, pg, pr, pa
								continue
							}
						}
					}

					bestB, bestG, bestR := pb, pg, pr
					bestLuma := weightedLuma(pb, pg, pr)

					prevB, prevG, prevR := pb, pg, pr
					for d := 1; d <= limitU; d++ {
						qOff := (y-d)*rowBytes + off
						qb, qg, qr := scratch[qOff], scratch[qOff+1], scratch[qOff+2]
						if maxDiffBGR(qb, qg, qr, prevB, prevG, prevR) > vertStep ||
							maxDiffBGR(qb, qg, qr, pb, pg, pr) > vertTotal {
							break
						}
						if lu := weightedLuma(qb, qg, qr); lu > bestLuma {
							bestLuma = lu
							bestB, bestG, bestR = qb, qg, qr
						}
						prevB, prevG, prevR = qb, qg, qr
					}

					prevB, prevG, prevR = pb, pg, pr
					for d := 1; d <= limitD; d++ {
						qOff := (y+d)*rowBytes + off
						qb, qg, qr := scratch[qOff], scratch[qOff+1], scratch[qOff+2]
						if maxDiffBGR(qb, qg, qr, prevB, prevG, prevR) > vertStep ||
							maxDiffBGR(qb, qg, qr, pb, pg, pr) > vertTotal {
							break
						}
						if lu := weightedLuma(qb, qg, qr); lu > bestLuma {
							bestLuma = lu
							bestB, bestG, bestR = qb, qg, qr
						}
						prevB, prevG, prevR = qb, qg, qr
					}

					dstRow[off], dstRow[off+1], dstRow[off+2], dstRow[off+3] = bestB, bestG, bestR, pa
				}
			}
		} else {
			for y := 0; y < height; y++ {
				copy(pix[y*stride:y*stride+rowBytes], scratch[y*rowBytes:(y+1)*rowBytes])
			}
		}
	}
}
