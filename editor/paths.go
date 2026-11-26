// Package editor 实现素材编辑器的文件系统仓储：包目录的读取/新建/保存、
// 统一校验、WebP 导入与方形裁剪、缩略图缓存，以及素材包检查和题目预览。
//
// 设计约束（见 docs/editor.md）：
//   - 与线上服务共用同一份 meta.json 与包目录结构，双向兼容；
//   - 保存结果必须能被 core.DirectoryProvider(Strict) 加载，因此校验只在这里实现一份；
//   - 所有路径都必须落在 PACKS_DIR 内，文件名只允许纯 basename。
package editor

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

var (
	// ErrBadPath 表示包 ID / 文件名不合法（含路径穿越、保留名、非法字符）。
	ErrBadPath = errors.New("路径不合法")
	// ErrNotFound 表示素材包或文件不存在。
	ErrNotFound = errors.New("资源不存在")
	// ErrExists 表示同名素材包已存在。
	ErrExists = errors.New("资源已存在")
	// ErrFileInUse 表示文件仍被 meta.json 引用，不能删除。
	ErrFileInUse = errors.New("文件仍被素材包引用")
	// ErrUnsupportedMedia 表示上传的文件不是受支持的图片格式。
	ErrUnsupportedMedia = errors.New("不支持的图片格式")
	// ErrDecode 表示图片无法解码。
	ErrDecode = errors.New("图片无法解码")
	// ErrTooManyPixels 表示图片像素数超过 MAX_SOURCE_IMAGE_PIXELS。
	ErrTooManyPixels = errors.New("图片像素数超过上限")
	// ErrInvalidCrop 表示裁剪矩形越界或尺寸非法。
	ErrInvalidCrop = errors.New("裁剪区域不合法")
	// ErrUploadTooLarge 表示上传文件超过 EDITOR_MAX_UPLOAD_MB。
	ErrUploadTooLarge = errors.New("上传文件过大")
	// ErrValidation 表示素材包校验不通过（明细见 *ValidationError）。
	ErrValidation = errors.New("素材包校验不通过")
)

// imageExts 是编辑器允许读写的图片扩展名（小写，含点）。
// 白名单同时用于 file/original 端点，避免把 meta.json 之类的文件当图片发出去。
var imageExts = map[string]bool{
	".webp": true,
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".bmp":  true,
}

// windowsReserved 是 Windows 上不能作为文件/目录名的保留名（不含扩展名比较）。
var windowsReserved = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true,
	"com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true,
	"lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
	"conin$": true, "conout$": true,
}

// invalidNameRunes 是 Windows 文件名里不允许出现的字符；跨平台统一拒绝，
// 免得在 Windows 上编辑过的包拷到 Linux 容器里出现诡异行为。
const invalidNameRunes = `<>:"/\|?*`

const maxPackIDLen = 64

// ValidatePackID 校验素材包目录名（= 线上服务的 pack ID）。
// 允许中文，但拒绝路径分隔符、控制字符、Windows 保留名与首尾点/空格。
func ValidatePackID(id string) error {
	if id == "" {
		return fmt.Errorf("%w：素材包 ID 不能为空", ErrBadPath)
	}
	if len(id) > maxPackIDLen {
		return fmt.Errorf("%w：素材包 ID 过长（最多 %d 字节）", ErrBadPath, maxPackIDLen)
	}
	if id != strings.TrimSpace(id) {
		return fmt.Errorf("%w：素材包 ID 首尾不能有空白", ErrBadPath)
	}
	if id == "." || id == ".." {
		return fmt.Errorf("%w：素材包 ID 不能是 %q", ErrBadPath, id)
	}
	if strings.HasPrefix(id, ".") {
		return fmt.Errorf("%w：素材包 ID 不能以 . 开头", ErrBadPath)
	}
	if strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("%w：素材包 ID 不能包含路径分隔符", ErrBadPath)
	}
	if strings.HasSuffix(id, ".") || strings.HasSuffix(id, " ") {
		return fmt.Errorf("%w：素材包 ID 不能以点或空格结尾", ErrBadPath)
	}
	for _, r := range id {
		if r == 0 || r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w：素材包 ID 含控制字符", ErrBadPath)
		}
		if strings.ContainsRune(invalidNameRunes, r) {
			return fmt.Errorf("%w：素材包 ID 不能包含 %q", ErrBadPath, string(r))
		}
	}
	if windowsReserved[strings.ToLower(id)] {
		return fmt.Errorf("%w：素材包 ID %q 是系统保留名", ErrBadPath, id)
	}
	return nil
}

// ValidateFileName 校验素材包内文件名：必须是纯 basename，且是无害的图片扩展名。
func ValidateFileName(name string) error {
	if err := checkBareName(name); err != nil {
		return err
	}
	if !IsImageName(name) {
		return fmt.Errorf("%w：只允许图片文件（%s）", ErrBadPath, strings.Join(imageExtList(), " / "))
	}
	if stemOf(name) == "" {
		return fmt.Errorf("%w：文件名缺少主体（去扩展名后为空）", ErrBadPath)
	}
	return nil
}

// IsImageName 判断文件名是否带受支持的图片扩展名。
func IsImageName(name string) bool {
	return imageExts[strings.ToLower(filepath.Ext(name))]
}

// checkBareName 校验一个不含目录的文件名：不能为空、不能带分隔符、
// 不能是 "."/".."、不能含 Windows 非法字符、不能是保留名、不能以点/空格结尾。
func checkBareName(name string) error {
	if name == "" {
		return fmt.Errorf("%w：文件名不能为空", ErrBadPath)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("%w：文件名不能是 %q", ErrBadPath, name)
	}
	if len(name) > 200 {
		return fmt.Errorf("%w：文件名过长", ErrBadPath)
	}
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("%w：文件名不能包含路径分隔符", ErrBadPath)
	}
	if filepath.Base(name) != name {
		return fmt.Errorf("%w：文件名必须位于素材包根目录", ErrBadPath)
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return fmt.Errorf("%w：文件名不能以点或空格结尾", ErrBadPath)
	}
	for _, r := range name {
		if r == 0 || r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w：文件名含控制字符", ErrBadPath)
		}
		if strings.ContainsRune(invalidNameRunes, r) {
			return fmt.Errorf("%w：文件名不能包含 %q", ErrBadPath, string(r))
		}
	}
	if windowsReserved[strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))] {
		return fmt.Errorf("%w：文件名 %q 是系统保留名", ErrBadPath, name)
	}
	return nil
}

// SanitizeStem 把用户给的原始文件名（可能含路径、非法字符）整理成可用作
// 文件名的 stem：非法字符替换为下划线，去掉首尾点/空格，保留中文。
func SanitizeStem(raw string) string {
	// 只取 basename：浏览器可能传来 "C:\fakepath\a.png" 这种。
	raw = strings.ReplaceAll(raw, `\`, "/")
	if i := strings.LastIndexByte(raw, '/'); i >= 0 {
		raw = raw[i+1:]
	}
	raw = strings.TrimSuffix(raw, filepath.Ext(raw))

	var b strings.Builder
	lastUnderscore := false
	for _, r := range raw {
		bad := r < 0x20 || r == 0x7f || strings.ContainsRune(invalidNameRunes, r) || unicode.IsSpace(r)
		if bad {
			if !lastUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				lastUnderscore = true
			}
			continue
		}
		b.WriteRune(r)
		lastUnderscore = false
	}

	stem := strings.Trim(b.String(), "._ ")
	if stem == "" {
		return "image"
	}
	if len([]rune(stem)) > 120 {
		stem = string([]rune(stem)[:120])
	}
	if windowsReserved[strings.ToLower(stem)] {
		stem = "_" + stem
	}
	return stem
}

func imageExtList() []string {
	return []string{".webp", ".png", ".jpg", ".jpeg", ".gif", ".bmp"}
}
