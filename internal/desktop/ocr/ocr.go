// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

// Package ocr recognizes text in a decoded remote desktop frame on the client.
package ocr

import (
	"context"
	"errors"
	"image"
	"strings"
	"unicode"
)

const maxFramePixels = 16 << 20

type Text struct {
	Value      string
	Bounds     image.Rectangle
	Confidence float64
}

func Recognize(ctx context.Context, width, height int, bgra []byte) ([]Text, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if width <= 0 || height <= 0 || width > maxFramePixels/height || len(bgra) != width*height*4 {
		return nil, errors.New("invalid or oversized remote desktop frame")
	}
	result, err := recognize(width, height, bgra)
	if err == nil {
		err = ctx.Err()
	}
	return result, err
}

// Close 释放常驻的本机 OCR 辅助进程或底层资源（空闲或再次调用 Recognize 时会按需自动重建）。
func Close() {
	closeEngine()
}

// compactCJKSpaces 移除 Windows OcrLine 在相邻中日韩汉字/全角字符之间人为插入的分词空格，同时保留英文与数字间的正常空格。
func compactCJKSpaces(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || !strings.ContainsRune(s, ' ') {
		return s
	}
	runes := []rune(s)
	out := make([]rune, 0, len(runes))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == ' ' {
			// 合并连续空格并检查前后是否为 CJK 字符。
			j := i + 1
			for j < len(runes) && runes[j] == ' ' {
				j++
			}
			if len(out) > 0 && j < len(runes) && isCJKRune(out[len(out)-1]) && isCJKRune(runes[j]) {
				i = j - 1
				continue
			}
			out = append(out, ' ')
			i = j - 1
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r) ||
		(r >= 0x3000 && r <= 0x303F) ||
		(r >= 0xFF01 && r <= 0xFF60)
}
