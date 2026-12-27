// Caston · 解析文字、语音转写、图文和文件资源。

package feishu

import (
	"encoding/json"
	"errors"
	"strings"
)

type Resource struct {
	Message, Key, Name, Kind string
}

type postPart struct {
	Tag, Text string
	ImageKey  string `json:"image_key"`
	FileKey   string `json:"file_key"`
	FileName  string `json:"file_name"`
}

type postBody struct {
	Title   string
	Content [][]postPart
}

func ParseIncoming(mid, kind, raw string) (string, []Resource, error) {
	// Caston：只使用飞书随语音附带的文字，绝不将录音标识或整段 JSON 当作指令。
	if kind == "audio" {
		var voice struct {
			SpeechToText string `json:"speech_to_text"`
			Transcript   string `json:"transcript"`
			Text         string `json:"text"`
		}
		if err := json.Unmarshal([]byte(raw), &voice); err != nil {
			return "", nil, err
		}
		for _, field := range []string{voice.SpeechToText, voice.Transcript, voice.Text} {
			if text := strings.TrimSpace(field); text != "" {
				return text, nil, nil
			}
		}
		return "", nil, nil
	}
	var part postPart
	if err := json.Unmarshal([]byte(raw), &part); err != nil {
		return "", nil, err
	}
	switch kind {
	case "text":
		return strings.TrimSpace(part.Text), nil, nil
	case "image":
		return "", []Resource{{mid, part.ImageKey, "image", "image"}}, nil
	case "file":
		return "", []Resource{{mid, part.FileKey, part.FileName, "file"}}, nil
	case "post":
		var post postBody
		if err := json.Unmarshal([]byte(raw), &post); err != nil {
			return "", nil, err
		}
		if len(post.Content) == 0 {
			var localized struct {
				ZH postBody `json:"zh_cn"`
				EN postBody `json:"en_us"`
			}
			if err := json.Unmarshal([]byte(raw), &localized); err != nil {
				return "", nil, err
			}
			post = localized.ZH
			if len(post.Content) == 0 {
				post = localized.EN
			}
		}
		var refs []Resource
		lines := []string{post.Title}
		for _, line := range post.Content {
			var text strings.Builder
			for _, p := range line {
				switch p.Tag {
				case "text", "a", "code_block", "md":
					text.WriteString(p.Text)
				case "img", "image":
					refs = append(refs, Resource{mid, p.ImageKey, "image", "image"})
				case "file":
					refs = append(refs, Resource{mid, p.FileKey, p.FileName, "file"})
				}
			}
			lines = append(lines, text.String())
		}
		return strings.TrimSpace(strings.Join(lines, "\n")), refs, nil
	}
	return "", nil, errors.New("不支持的消息类型")
}
