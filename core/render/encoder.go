package render

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strings"
)

// 合成图的输出格式。
const (
	FormatWebP = "webp"
	FormatPNG  = "png"
	FormatJPEG = "jpeg"
)

// NormalizeFormat 校验并归一化输出格式，空值视为 webp。
func NormalizeFormat(format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", FormatWebP:
		return FormatWebP, nil
	case FormatPNG:
		return FormatPNG, nil
	case FormatJPEG:
		return FormatJPEG, nil
	}
	return "", fmt.Errorf("不支持的图片格式: %s", format)
}

// EncodeImage 按格式编码合成图，返回字节与对应的 Content-Type。
// quality 作用于有损的 webp 与 jpeg，method 仅 webp 使用。
func EncodeImage(img image.Image, format string, quality, method int) ([]byte, string, error) {
	var buf bytes.Buffer
	switch format {
	case FormatPNG:
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := encoder.Encode(&buf, img); err != nil {
			return nil, "", fmt.Errorf("png encode 失败: %w", err)
		}
		return buf.Bytes(), "image/png", nil
	case FormatJPEG:
		// jpeg 没有透明通道，直接编码会把半透明像素写成黑色，先合成到白色底上。
		opaque := image.NewRGBA(img.Bounds())
		draw.Draw(opaque, opaque.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(opaque, opaque.Bounds(), img, img.Bounds().Min, draw.Over)
		if err := jpeg.Encode(&buf, opaque, &jpeg.Options{Quality: quality}); err != nil {
			return nil, "", fmt.Errorf("jpeg encode 失败: %w", err)
		}
		return buf.Bytes(), "image/jpeg", nil
	}
	data, err := EncodeWebP(img, quality, method)
	return data, "image/webp", err
}
