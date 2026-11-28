// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

// 1x1 合法 PNG 图像字节。
var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
	0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
	0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
	0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
	0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}

func TestToolMessagesWithImagesAcrossAllWireFormats(t *testing.T) {
	shot := Image{MediaType: ImagePNG, Data: tinyPNG}
	req := Request{
		Model: "vision-model",
		Messages: []Message{
			{Role: RoleUser, Text: "Click the Start button"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "call_1", Name: "desktop_screenshot", Arguments: "{}"}}},
			{Role: RoleTool, ToolCallID: "call_1", Text: `{"image_width":1280,"image_height":720}`, Images: []Image{shot}},
		},
	}

	// 1. Anthropic Messages API：验证 tool_result 的 content 为包含 image 与 text 的多模态块数组。
	an := &anthropic{}
	anBody, err := an.buildBody(req)
	if err != nil {
		t.Fatalf("anthropic buildBody failed: %v", err)
	}
	if !strings.Contains(string(anBody), `"type":"tool_result"`) || !strings.Contains(string(anBody), `"media_type":"image/png"`) {
		t.Fatalf("anthropic body missing multimodal tool_result: %s", anBody)
	}

	// 2. OpenAI Chat Completions：验证 tool 消息后紧跟一条携带 image_url 的 user 消息，保持 tool_calls 配对合法。
	oa := &openAI{}
	oaBody, err := oa.buildBody(req)
	if err != nil {
		t.Fatalf("openai buildBody failed: %v", err)
	}
	var oaParsed struct {
		Messages []struct {
			Role       string          `json:"role"`
			ToolCallID string          `json:"tool_call_id"`
			Content    json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(oaBody, &oaParsed); err != nil {
		t.Fatalf("unmarshal openai body: %v", err)
	}
	if len(oaParsed.Messages) != 4 {
		t.Fatalf("expected 4 messages in OpenAI payload, got %d: %s", len(oaParsed.Messages), oaBody)
	}
	if oaParsed.Messages[2].Role != "tool" || oaParsed.Messages[2].ToolCallID != "call_1" {
		t.Fatalf("expected message[2] to be tool result, got %+v", oaParsed.Messages[2])
	}
	if oaParsed.Messages[3].Role != "user" || !strings.Contains(string(oaParsed.Messages[3].Content), "data:image/png;base64,") {
		t.Fatalf("expected message[3] to carry screenshot image_url, got %s", oaParsed.Messages[3].Content)
	}

	// 3. OpenAI Responses API：验证 function_call_output 后紧跟一条携带 input_image 的 user 输入项。
	rs := &openAIResponses{}
	rsBody, err := rs.buildBody(req)
	if err != nil {
		t.Fatalf("responses buildBody failed: %v", err)
	}
	if !strings.Contains(string(rsBody), `"type":"function_call_output"`) || !strings.Contains(string(rsBody), `"type":"input_image"`) {
		t.Fatalf("responses body missing input_image after function_call_output: %s", rsBody)
	}

	// 4. Assistant 消息依然禁止携带图像。
	badReq := Request{
		Model:    "vision-model",
		Messages: []Message{{Role: RoleAssistant, Text: "hi", Images: []Image{shot}}},
	}
	if _, err := oa.buildBody(badReq); err == nil {
		t.Fatal("expected error when assistant message carries images")
	}
}
