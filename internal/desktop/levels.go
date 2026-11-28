// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package desktop

// DisplayLevels 定义远程桌面客户端本地渲染时的显示色阶范围与对比度映射模式。
// 支持全色阶（0-255 PC Full Swing）以及标准广播视频色阶（16-235 Studio Swing）等线性色阶曲线，
// 在客户端渲染与截屏导出阶段实时查表完成黑位/白位钳位与线性对比度拉伸，不修改远端画面。
type DisplayLevels string

const (
	// DisplayLevelsFull 保持 0-255 原始全色阶无损输出。
	DisplayLevelsFull DisplayLevels = ""
	// DisplayLevelsSoft 柔和对比度增强（10-242）。
	DisplayLevelsSoft DisplayLevels = "soft"
	// DisplayLevelsStudio 标准视频/演播室色阶（16-235，ITU-R BT.601/BT.709 Studio Swing）。
	DisplayLevelsStudio DisplayLevels = "studio"
	// DisplayLevelsHigh 高对比度色阶拉伸（28-218）。
	DisplayLevelsHigh DisplayLevels = "high"
)

// Valid 判断显示色阶范围枚举值是否合法。
func (levels DisplayLevels) Valid() bool {
	switch levels {
	case DisplayLevelsFull, DisplayLevelsSoft, DisplayLevelsStudio, DisplayLevelsHigh:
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

// ApplyBGRA 原位对 BGRA 像素矩形应用显示色阶查找表，Alpha 通道保持不变。
func (levels DisplayLevels) ApplyBGRA(pix []byte, width, height, stride int) {
	table, ok := levels.lut()
	if !ok || width <= 0 || height <= 0 || stride < width*4 {
		return
	}
	if len(pix) < (height-1)*stride+width*4 {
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
