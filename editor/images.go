package editor

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	// 注册 webp 解码器，使 image.Decode / image.DecodeConfig 能直接读 webp。
	_ "github.com/gen2brain/webp"
	xdraw "golang.org/x/image/draw"

	"moetcha/core/render"
)

const defaultThumbWidth = 320

// imageDecodeConfig 只解析图片头。
func imageDecodeConfig(r io.Reader) (image.Config, string, error) {
	return image.DecodeConfig(r)
}

// readImageConfig 返回磁盘上图片的像素尺寸（只读文件头）。
func readImageConfig(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	cfg, _, err := imageDecodeConfig(f)
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

// decodeImageBytes 完整解码一张图片。
func decodeImageBytes(buf []byte) (image.Image, string, error) {
	img, format, err := image.Decode(bytes.NewReader(buf))
	if err != nil {
		return nil, "", fmt.Errorf("%w：%v", ErrDecode, err)
	}
	return img, format, nil
}

// ImportImage 把上传的图片转成 WebP 写入素材包目录，返回最终文件名与尺寸。
// 保留原始像素尺寸（裁剪交给 Crop），命名冲突时自动加 _1/_2 后缀。
func (s *Store) ImportImage(packID, originalName string, r io.Reader) (ImageFile, error) {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return ImageFile{}, err
	}

	buf, err := readAllLimited(r, s.opts.MaxUploadBytes)
	if err != nil {
		return ImageFile{}, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(buf))
	if err != nil {
		return ImageFile{}, fmt.Errorf("%w：%v", ErrUnsupportedMedia, err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > int64(s.opts.MaxPixels) {
		return ImageFile{}, fmt.Errorf("%w：%d×%d 超过 %d 像素上限", ErrTooManyPixels, cfg.Width, cfg.Height, s.opts.MaxPixels)
	}
	img, _, err := decodeImageBytes(buf)
	if err != nil {
		return ImageFile{}, err
	}

	encoded, err := render.EncodeWebP(img, s.opts.WebPQuality, s.opts.WebPMethod)
	if err != nil {
		return ImageFile{}, err
	}

	name, err := s.uniqueFileName(dir, SanitizeStem(originalName))
	if err != nil {
		return ImageFile{}, err
	}
	target := filepath.Join(dir, name)
	if err := writeFileAtomic(target, encoded); err != nil {
		return ImageFile{}, err
	}
	s.invalidateDimensions(target)

	return ImageFile{
		Name:      name,
		Bytes:     int64(len(encoded)),
		Width:     img.Bounds().Dx(),
		Height:    img.Bounds().Dy(),
		UpdatedAt: s.opts.Clock(),
	}, nil
}

// Crop 从 source 的取景原图裁出一个方形区域，写入目标文件 name。
// name 与 source 相同时为原位重新取景；不同时派生出新的素材文件，source 保持不变。
// 目标已存在时被覆盖。原图缓存缺失时会由 source 当前图片自动建立，因此裁剪始终可用。
func (s *Store) Crop(packID, source, name string, x, y, size, quality int) (ImageFile, error) {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return ImageFile{}, err
	}
	if _, err := s.filePath(dir, source); err != nil {
		return ImageFile{}, err
	}
	target, err := s.filePath(dir, name)
	if err != nil {
		return ImageFile{}, err
	}

	original, err := s.EnsureOriginal(packID, source)
	if err != nil {
		return ImageFile{}, err
	}
	originalBytes, err := os.ReadFile(original)
	if err != nil {
		return ImageFile{}, fmt.Errorf("读取原图失败：%w", err)
	}
	src, _, err := decodeImageBytes(originalBytes)
	if err != nil {
		return ImageFile{}, err
	}
	bounds := src.Bounds()
	if size <= 0 || x < 0 || y < 0 || x+size > bounds.Dx() || y+size > bounds.Dy() {
		return ImageFile{}, fmt.Errorf("%w：x=%d y=%d size=%d，原图 %d×%d", ErrInvalidCrop, x, y, size, bounds.Dx(), bounds.Dy())
	}

	cropped := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(cropped, cropped.Bounds(), src, image.Point{X: bounds.Min.X + x, Y: bounds.Min.Y + y}, draw.Src)

	encoded, err := render.EncodeWebP(cropped, clampQuality(quality, s.opts.WebPQuality), s.opts.WebPMethod)
	if err != nil {
		return ImageFile{}, err
	}
	if err := writeFileAtomic(target, encoded); err != nil {
		return ImageFile{}, err
	}
	s.invalidateDimensions(target)
	s.invalidateThumbs(packID, name)
	if name == source {
		s.writeCropState(dir, name, CropRect{X: x, Y: y, Size: size})
	} else {
		// 派生文件以本次裁剪结果为新起点，它名下的旧取景原图与裁剪记录一并作废。
		s.deleteCropState(dir, name)
		if original, origErr := s.OriginalPath(dir, name); origErr == nil {
			_ = os.Remove(original)
		}
	}

	return ImageFile{
		Name:      name,
		Bytes:     int64(len(encoded)),
		Width:     size,
		Height:    size,
		UpdatedAt: s.opts.Clock(),
	}, nil
}

// ResetCrop 用取景原图覆盖当前文件，撤销裁剪。
func (s *Store) ResetCrop(packID, name string) (ImageFile, error) {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return ImageFile{}, err
	}
	target, err := s.filePath(dir, name)
	if err != nil {
		return ImageFile{}, err
	}
	original, err := s.EnsureOriginal(packID, name)
	if err != nil {
		return ImageFile{}, err
	}
	if filepath.Clean(original) == filepath.Clean(target) {
		return ImageFile{}, fmt.Errorf("原图与当前文件相同，无需还原")
	}
	data, err := os.ReadFile(original)
	if err != nil {
		return ImageFile{}, fmt.Errorf("读取原图失败：%w", err)
	}
	if err := writeFileAtomic(target, data); err != nil {
		return ImageFile{}, err
	}
	s.invalidateDimensions(target)
	s.invalidateThumbs(packID, name)
	s.deleteCropState(dir, name)
	width, height, _ := s.dimensions(target)
	return ImageFile{
		Name:      name,
		Bytes:     int64(len(data)),
		Width:     width,
		Height:    height,
		UpdatedAt: s.opts.Clock(),
	}, nil
}

// EnsureOriginal 返回（必要时创建）某张图的整幅原图缓存。
// 目录布局：<pack>/.moetcha-editor/grid-originals/<stem>.webp。
func (s *Store) EnsureOriginal(packID, name string) (string, error) {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return "", err
	}
	current, err := s.filePath(dir, name)
	if err != nil {
		return "", err
	}
	if !fileExists(current) {
		return "", fmt.Errorf("%w：图片 %s 不存在", ErrNotFound, name)
	}
	original, err := s.OriginalPath(dir, name)
	if err != nil {
		return "", err
	}
	if fileExists(original) {
		return original, nil
	}
	if err := os.MkdirAll(filepath.Dir(original), 0o755); err != nil {
		return "", fmt.Errorf("创建原图缓存目录失败：%w", err)
	}
	// 裁剪记录以原图为参照；原图缓存缺失时按当前图片重建，旧记录随之作废。
	s.deleteCropState(dir, name)

	if strings.EqualFold(filepath.Ext(name), ".webp") {
		data, readErr := os.ReadFile(current)
		if readErr != nil {
			return "", fmt.Errorf("读取图片失败：%w", readErr)
		}
		if err := writeFileAtomic(original, data); err != nil {
			return "", err
		}
		return original, nil
	}

	img, err := render.LoadImage(current)
	if err != nil {
		return "", err
	}
	encoded, err := render.EncodeWebP(img, s.opts.WebPQuality, s.opts.WebPMethod)
	if err != nil {
		return "", err
	}
	if err := writeFileAtomic(original, encoded); err != nil {
		return "", err
	}
	return original, nil
}

// Thumbnail 生成（或读取缓存）指定宽度的缩略图。
// 缓存写在系统缓存目录，避免污染素材包目录。
func (s *Store) Thumbnail(packID, name string, width int) ([]byte, bool, error) {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return nil, false, err
	}
	source, err := s.filePath(dir, name)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Stat(source)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, fmt.Errorf("%w：图片 %s 不存在", ErrNotFound, name)
		}
		return nil, false, err
	}
	if width <= 0 {
		width = defaultThumbWidth
	}
	if width < 32 {
		width = 32
	}
	if width > 1024 {
		width = 1024
	}

	cachePath := ""
	if s.thumbDir != "" {
		cachePath = filepath.Join(s.thumbDir, thumbPackKey(packID), thumbNameKey(name),
			fmt.Sprintf("%d_%d_%d.webp", width, info.ModTime().UnixNano(), info.Size()))
		if data, readErr := os.ReadFile(cachePath); readErr == nil {
			return data, true, nil
		}
	}

	img, err := render.LoadImage(source)
	if err != nil {
		return nil, false, fmt.Errorf("%w：%v", ErrDecode, err)
	}
	bounds := img.Bounds()
	if bounds.Dx() <= width && bounds.Dy() <= width {
		data, readErr := os.ReadFile(source)
		if readErr != nil {
			return nil, false, readErr
		}
		// 原图本身就够小：直接回原字节，调用方按内容嗅探 MIME。
		return data, false, nil
	}

	scale := float64(width) / float64(bounds.Dx())
	if bounds.Dy() > bounds.Dx() {
		scale = float64(width) / float64(bounds.Dy())
	}
	targetW := int(float64(bounds.Dx()) * scale)
	targetH := int(float64(bounds.Dy()) * scale)
	if targetW < 1 {
		targetW = 1
	}
	if targetH < 1 {
		targetH = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)

	encoded, err := render.EncodeWebP(dst, s.opts.WebPQuality, s.opts.WebPMethod)
	if err != nil {
		return nil, false, err
	}
	if cachePath != "" {
		if err := writeFileAtomic(cachePath, encoded); err != nil {
			// 缓存写不进去不影响本次返回。
			_ = err
		}
	}
	return encoded, true, nil
}

// DeleteFile 删除素材包内的图片文件；仍被 meta 引用时拒绝。
func (s *Store) DeleteFile(packID, name string) error {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return err
	}
	target, err := s.filePath(dir, name)
	if err != nil {
		return err
	}
	raw, readErr := os.ReadFile(filepath.Join(dir, metaFileName))
	if readErr == nil {
		if meta, _, parseErr := parseMeta(raw); parseErr == nil {
			for _, img := range meta.GridImages {
				if strings.EqualFold(img.File, name) {
					return fmt.Errorf("%w：%s 仍被 Grid 图片列表引用", ErrFileInUse, name)
				}
			}
			for _, img := range meta.ClickImages {
				if strings.EqualFold(img.File, name) {
					return fmt.Errorf("%w：%s 仍被 Click 图片列表引用", ErrFileInUse, name)
				}
			}
		}
	}
	if err := os.Remove(target); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%w：图片 %s 不存在", ErrNotFound, name)
		}
		return fmt.Errorf("删除图片失败：%w", err)
	}
	s.invalidateDimensions(target)
	if original, origErr := s.OriginalPath(dir, name); origErr == nil {
		_ = os.Remove(original)
	}
	s.deleteCropState(dir, name)
	s.invalidateThumbs(packID, name)
	return nil
}

// OpenImage 打开素材包内的图片文件（供 HTTP 层用 ServeContent 支持 Range）。
func (s *Store) OpenImage(packID, name string) (*os.File, os.FileInfo, error) {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return nil, nil, err
	}
	target, err := s.filePath(dir, name)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("%w：图片 %s 不存在", ErrNotFound, name)
		}
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if info.IsDir() {
		_ = f.Close()
		return nil, nil, fmt.Errorf("%w：%s 不是文件", ErrNotFound, name)
	}
	return f, info, nil
}

// uniqueFileName 在包目录里为 stem 找一个不冲突的 .webp 文件名。
// 同时避开 meta 中已登记的 stem（即使对应文件暂时缺失），防止制造同名冲突。
func (s *Store) uniqueFileName(dir, stem string) (string, error) {
	reserved := map[string]struct{}{}
	if raw, err := os.ReadFile(filepath.Join(dir, metaFileName)); err == nil {
		if meta, _, parseErr := parseMeta(raw); parseErr == nil {
			for _, img := range meta.GridImages {
				reserved[strings.ToLower(stemOf(img.File))] = struct{}{}
			}
			for _, img := range meta.ClickImages {
				reserved[strings.ToLower(stemOf(img.File))] = struct{}{}
			}
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("读取素材包目录失败：%w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		reserved[strings.ToLower(stemOf(entry.Name()))] = struct{}{}
	}

	candidate := stem
	for i := 1; ; i++ {
		if _, clash := reserved[strings.ToLower(candidate)]; !clash {
			name := candidate + ".webp"
			if !fileExists(filepath.Join(dir, name)) {
				return name, nil
			}
		}
		if i > 9999 {
			return "", fmt.Errorf("无法为 %s 生成唯一文件名", stem)
		}
		candidate = stem + "_" + strconv.Itoa(i)
	}
}

// thumbNameKey 把文件名散列成缓存子目录名（避免非法字符与过长路径）。
func thumbNameKey(name string) string {
	sum := sha1.Sum([]byte(strings.ToLower(name)))
	return hex.EncodeToString(sum[:8])
}

// invalidateThumbs 删除某张图的全部缩略图缓存目录。
func (s *Store) invalidateThumbs(packID, name string) {
	if s.thumbDir == "" {
		return
	}
	_ = os.RemoveAll(filepath.Join(s.thumbDir, thumbPackKey(packID), thumbNameKey(name)))
}

// readAllLimited 读取全部内容，超过 limit 时返回 ErrTooManyPixels（由调用方改判 413）。
func readAllLimited(r io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		return io.ReadAll(r)
	}
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("读取上传内容失败：%w", err)
	}
	if n > limit {
		return nil, fmt.Errorf("%w：文件超过 %d 字节", ErrUploadTooLarge, limit)
	}
	return buf.Bytes(), nil
}

func clampQuality(requested, fallback int) int {
	if requested > 0 && requested <= 100 {
		return requested
	}
	return fallback
}
