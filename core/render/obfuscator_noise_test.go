package render

import (
	"image"
	"testing"
)

// TestNoiseObfuscatorMono 验证灰度噪声：所有被改写的像素都是灰度（R=G=B），
// 不会破坏以色彩属性（发色/瞳色）为判别依据的验证码可读性。
func TestNoiseObfuscatorMono(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := range src.Pix {
		src.Pix[i] = 255 // 不透明白底
	}

	out, err := NoiseObfuscator{Density: 0.5, Seed: 42, Style: NoiseStyleMono}.Apply(src)
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	changed := 0
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			r, g, b, _ := out.At(x, y).RGBA()
			if r == 65535 && g == 65535 && b == 65535 {
				continue // 未被噪声改写
			}
			changed++
			if r != g || g != b {
				t.Fatalf("灰度噪声在 (%d,%d) 产生彩色像素 R=%d G=%d B=%d", x, y, r, g, b)
			}
		}
	}
	if changed == 0 {
		t.Fatal("噪声未生效")
	}
}

// TestNoiseObfuscatorClosedByDensity 验证 density<=0 与空输入的直通语义。
func TestNoiseObfuscatorClosedByDensity(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 8, 8))
	out, err := NoiseObfuscator{Density: 0, Seed: 42, Style: NoiseStyleMono}.Apply(src)
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if out != image.Image(src) {
		t.Fatal("density<=0 应直通返回原图")
	}

	if img, err := (NoiseObfuscator{Density: 0.1}).Apply(nil); err != nil || img != nil {
		t.Fatalf("nil 输入应返回 nil,nil, got %v,%v", img, err)
	}
}
