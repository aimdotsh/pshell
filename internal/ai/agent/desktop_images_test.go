// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"testing"

	"pshell/internal/ai/llm"
)

func TestPruneToolImagesKeepsOnlyLatestScreenshots(t *testing.T) {
	img := func(tag byte) []llm.Image {
		return []llm.Image{{MediaType: llm.ImageJPEG, Data: []byte{0xff, 0xd8, 0xff, tag}}}
	}
	msgs := []llm.Message{
		{Role: llm.RoleUser, Text: "inspect", Images: img(1)}, // 用户主动上传的图片必须始终保留
		{Role: llm.RoleTool, ToolCallID: "c1", Text: "shot1", Images: img(2)},
		{Role: llm.RoleTool, ToolCallID: "c2", Text: "shot2", Images: img(3)},
		{Role: llm.RoleTool, ToolCallID: "c3", Text: "shot3", Images: img(4)},
	}

	pruned := pruneToolImages(msgs, 2)
	if len(pruned[0].Images) != 1 {
		t.Fatal("user attachment image must not be pruned")
	}
	if len(pruned[1].Images) != 0 {
		t.Fatal("oldest tool screenshot should have been pruned")
	}
	if len(pruned[2].Images) != 1 || len(pruned[3].Images) != 1 {
		t.Fatalf("latest 2 tool screenshots should be retained: %+v", pruned)
	}
	// 原始切片不可被原地篡改。
	if len(msgs[1].Images) != 1 {
		t.Fatal("pruneToolImages mutated input slice in place")
	}
}
