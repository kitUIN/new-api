package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

// ProcessImageTask runs only after the dispatch row has been claimed. Mark
// the side-effect boundary before invoking the shared gateway.
func ProcessImageTask(ctx context.Context, id string, start func() error) ([]byte, error) {
	task, exists, err := model.GetByOnlyTaskId(id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("drawing task %s missing", id)
	}
	msg, err := model.GetDrawingMessageByTaskId(id)
	if err != nil {
		return nil, err
	}
	req := buildImageGenerationRequest(msg)
	body, err := common.Marshal(req)
	path, contentType := "/v1/images/generations", "application/json"
	if task.Action == "edit" {
		path = "/v1/images/edits"
		body, contentType, err = buildImageEditRequestBody(msg)
	}
	if err != nil {
		return nil, fmt.Errorf("创建请求体失败: %w", err)
	}
	images, err := runDrawingRelay(ctx, task, req, path, contentType, body, start)
	if err != nil {
		return nil, err
	}
	stored, err := service.PersistDrawingImageResults(images)
	if err != nil {
		return nil, fmt.Errorf("保存图片结果失败: %w", err)
	}
	return common.Marshal(stored)
}

func buildImageGenerationRequest(msg *model.DrawingMessage) *dto.ImageRequest {
	return &dto.ImageRequest{
		Model:   msg.Model,
		Prompt:  msg.Prompt,
		Size:    msg.Size,
		Quality: msg.Quality,
	}
}

func buildImageEditRequestBody(msg *model.DrawingMessage) ([]byte, string, error) {
	var images []string
	if msg.ImageUrls != nil {
		if err := common.Unmarshal(msg.ImageUrls, &images); err != nil {
			return nil, "", fmt.Errorf("解析上传图片失败: %w", err)
		}
	}
	if len(images) == 0 {
		return nil, "", fmt.Errorf("image is required")
	}

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	writeField := func(key, value string) error {
		if value == "" {
			return nil
		}
		return writer.WriteField(key, value)
	}
	if err := writeField("model", msg.Model); err != nil {
		return nil, "", err
	}
	if err := writeField("prompt", msg.Prompt); err != nil {
		return nil, "", err
	}
	if err := writeField("size", msg.Size); err != nil {
		return nil, "", err
	}
	if err := writeField("quality", msg.Quality); err != nil {
		return nil, "", err
	}

	for i, rawImage := range images {
		imageBytes, mimeType, err := decodeDrawingUploadImage(rawImage)
		if err != nil {
			return nil, "", fmt.Errorf("解析第%d张上传图片失败: %w", i+1, err)
		}

		filename := fmt.Sprintf("image_%d%s", i+1, imageExtFromMimeType(mimeType))
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image"; filename="%s"`, filename))
		h.Set("Content-Type", mimeType)

		part, err := writer.CreatePart(h)
		if err != nil {
			return nil, "", fmt.Errorf("创建图片表单失败: %w", err)
		}
		if _, err := part.Write(imageBytes); err != nil {
			return nil, "", fmt.Errorf("写入图片表单失败: %w", err)
		}
	}

	if err := writer.Close(); err != nil {
		return nil, "", err
	}

	return buf.Bytes(), writer.FormDataContentType(), nil
}

func decodeDrawingUploadImage(raw string) ([]byte, string, error) {
	dataPart := strings.TrimSpace(raw)
	if strings.HasPrefix(dataPart, service.DrawingImageURLPrefix) {
		filename := strings.TrimPrefix(dataPart, service.DrawingImageURLPrefix)
		path, mimeType, err := service.ResolveDrawingImagePath(filename)
		if err != nil {
			return nil, "", err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, "", fmt.Errorf("read drawing image failed: %w", err)
		}
		if !strings.HasPrefix(mimeType, "image/") {
			return nil, "", fmt.Errorf("not an image: %s", mimeType)
		}
		return data, mimeType, nil
	}

	mimeType := ""
	if idx := strings.Index(dataPart, ","); idx != -1 && strings.HasPrefix(dataPart[:idx], "data:") {
		meta := dataPart[:idx]
		dataPart = dataPart[idx+1:]
		mimeType = strings.TrimPrefix(meta, "data:")
		if semi := strings.Index(mimeType, ";"); semi != -1 {
			mimeType = mimeType[:semi]
		}
		mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	}
	dataPart = strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '\t', ' ':
			return -1
		default:
			return r
		}
	}, dataPart)
	if dataPart == "" {
		return nil, "", fmt.Errorf("image base64 is empty")
	}

	data, err := base64.StdEncoding.DecodeString(dataPart)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(dataPart)
	}
	if err != nil {
		return nil, "", fmt.Errorf("decode image failed: %w", err)
	}

	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	if !strings.HasPrefix(mimeType, "image/") {
		return nil, "", fmt.Errorf("not an image: %s", mimeType)
	}

	return data, mimeType, nil
}

func imageExtFromMimeType(mimeType string) string {
	switch strings.ToLower(mimeType) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".png"
	}
}
