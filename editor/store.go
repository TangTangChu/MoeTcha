package editor

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	metaFileName      = "meta.json"
	editorDataDirName = ".moetcha-editor"
	originalDirName   = "grid-originals"
	cropStateDirName  = "crops"
)

// CropRect 记录某张图上次裁剪使用的方形区域，用于重新取景时恢复。
type CropRect struct {
	X    int `json:"x"`
	Y    int `json:"y"`
	Size int `json:"size"`
}

// PackSummary 是包列表里的一项：只做与文件内容无关的轻量检查，避免打开上百张图。
type PackSummary struct {
	ID           string    `json:"id"`
	PackName     string    `json:"pack_name"`
	GridImages   int       `json:"grid_images"`
	ClickImages  int       `json:"click_images"`
	Tags         int       `json:"tags"`
	DanglingTags int       `json:"dangling_tags"`
	Issues       int       `json:"issues"`
	UpdatedAt    time.Time `json:"updated_at"`
	// Broken 非空时表示这个目录不具备可用素材包形态（缺 meta.json 或解析失败）。
	Broken string `json:"broken,omitempty"`
}

// ImageFile 是素材包目录里的一张图片（可能未被 meta 引用）。
type ImageFile struct {
	Name      string    `json:"name"`
	Bytes     int64     `json:"bytes"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PackData 是打开一个素材包时返回的全部内容。
type PackData struct {
	ID         string      `json:"id"`
	Meta       Meta        `json:"meta"`
	Files      []ImageFile `json:"files"`
	Issues     []Issue     `json:"issues"`
	UpdatedAt  time.Time   `json:"updated_at"`
	TotalBytes int64       `json:"total_bytes"`
}

// ValidationError 携带逐条问题，供 HTTP 层回 422。
type ValidationError struct {
	Issues []Issue
}

func (e *ValidationError) Error() string {
	if len(e.Issues) == 0 {
		return "素材包校验不通过"
	}
	if len(e.Issues) == 1 {
		return "素材包校验不通过：" + e.Issues[0].Message
	}
	return fmt.Sprintf("素材包校验不通过（%d 个问题）：%s", len(e.Issues), e.Issues[0].Message)
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

// Options 是仓储的构造参数。
type Options struct {
	Root           string // 素材包根目录（PACKS_DIR）
	ThumbDir       string // 缩略图缓存目录（系统缓存目录下）
	MaxUploadBytes int64
	MaxPixels      int
	WebPQuality    int
	WebPMethod     int
	Clock          func() time.Time
}

// Store 是素材包的文件系统仓储。并发安全：所有写操作串行化。
type Store struct {
	root     string
	realRoot string
	thumbDir string
	opts     Options

	mu   sync.Mutex
	dims map[string]dimEntry
}

type dimEntry struct {
	size    int64
	modNano int64
	width   int
	height  int
	err     error
}

// NewStore 准备根目录（不存在则创建），并解析缩略图缓存目录。
func NewStore(opts Options) (*Store, error) {
	if strings.TrimSpace(opts.Root) == "" {
		return nil, fmt.Errorf("PACKS_DIR 为空")
	}
	abs, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, fmt.Errorf("解析素材包根目录失败：%w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("创建素材包根目录失败：%w", err)
	}
	realRoot, err := filepath.EvalSymlinks(abs)
	if err != nil {
		realRoot = abs
	}
	if opts.MaxPixels <= 0 {
		opts.MaxPixels = 16_000_000
	}
	if opts.WebPQuality <= 0 || opts.WebPQuality > 100 {
		opts.WebPQuality = 80
	}
	if opts.WebPMethod < 0 || opts.WebPMethod > 6 {
		opts.WebPMethod = 4
	}
	if opts.MaxUploadBytes <= 0 {
		opts.MaxUploadBytes = 32 << 20
	}
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	return &Store{
		root:     abs,
		realRoot: realRoot,
		thumbDir: opts.ThumbDir,
		opts:     opts,
		dims:     make(map[string]dimEntry),
	}, nil
}

// Root 返回素材包根目录的绝对路径。
func (s *Store) Root() string { return s.root }

// MaxUploadBytes 返回单文件上传上限。
func (s *Store) MaxUploadBytes() int64 { return s.opts.MaxUploadBytes }

// packDir 校验 pack ID 并返回其绝对路径，保证不会逃逸出根目录。
func (s *Store) packDir(id string) (string, error) {
	if err := ValidatePackID(id); err != nil {
		return "", err
	}
	dir := filepath.Join(s.root, id)
	rel, err := filepath.Rel(s.root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w：素材包 ID 逃逸出根目录", ErrBadPath)
	}
	return dir, nil
}

// existingPackDir 在 packDir 基础上要求目录确实存在，并复查软链接指向仍在根目录内。
func (s *Store) existingPackDir(id string) (string, error) {
	dir, err := s.packDir(id)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w：素材包 %s 不存在", ErrNotFound, id)
		}
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w：%s 不是目录", ErrNotFound, id)
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		rel, relErr := filepath.Rel(s.realRoot, real)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("%w：素材包目录指向了 PACKS_DIR 之外", ErrBadPath)
		}
	}
	return dir, nil
}

// filePath 返回素材包内某文件的绝对路径（文件名必须是纯 basename）。
func (s *Store) filePath(dir, name string) (string, error) {
	if err := ValidateFileName(name); err != nil {
		return "", err
	}
	full := filepath.Join(dir, name)
	if filepath.Dir(full) != filepath.Clean(dir) {
		return "", fmt.Errorf("%w：文件必须位于素材包根目录", ErrBadPath)
	}
	return full, nil
}

// List 返回根目录下所有素材包摘要。
func (s *Store) List() ([]PackSummary, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, fmt.Errorf("读取素材包根目录失败：%w", err)
	}
	out := make([]PackSummary, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		if strings.HasPrefix(id, ".") || ValidatePackID(id) != nil {
			continue
		}
		out = append(out, s.summarize(id))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *Store) summarize(id string) PackSummary {
	summary := PackSummary{ID: id, PackName: id}
	dir := filepath.Join(s.root, id)
	metaPath := filepath.Join(dir, metaFileName)
	info, err := os.Stat(metaPath)
	if err != nil {
		summary.Broken = "缺少 meta.json"
		summary.Issues = 1
		return summary
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		summary.Broken = "meta.json 读取失败"
		summary.Issues = 1
		return summary
	}
	meta, _, err := parseMeta(raw)
	if err != nil {
		summary.Broken = "meta.json 解析失败"
		summary.Issues = 1
		summary.UpdatedAt = info.ModTime()
		return summary
	}
	summary.PackName = meta.PackName
	summary.GridImages = len(meta.GridImages)
	summary.ClickImages = len(meta.ClickImages)
	summary.Tags = len(meta.TagDefs)
	summary.DanglingTags = len(danglingTags(meta))
	summary.Issues = len(Validate(meta, "", nil))
	summary.UpdatedAt = info.ModTime()
	return summary
}

// danglingTags 返回被图片/区域引用但未在 tag_defs 中定义的标签（已排序）。
func danglingTags(meta Meta) []string {
	seen := map[string]struct{}{}
	for _, img := range meta.GridImages {
		for _, tag := range img.Tags {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				continue
			}
			if _, defined := meta.TagDefs[tag]; !defined {
				seen[tag] = struct{}{}
			}
		}
	}
	for _, img := range meta.ClickImages {
		for _, region := range img.Regions {
			tag := strings.TrimSpace(region.Tag)
			if tag == "" {
				continue
			}
			if _, defined := meta.TagDefs[tag]; !defined {
				seen[tag] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for tag := range seen {
		out = append(out, tag)
	}
	sort.Strings(out)
	return out
}

// Create 新建素材包目录，并写入一份空 meta.json，使服务端随时可以加载。
func (s *Store) Create(id string) (*PackData, error) {
	dir, err := s.packDir(id)
	if err != nil {
		return nil, err
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		return nil, fmt.Errorf("%w：素材包 %s 已存在", ErrExists, id)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建素材包目录失败：%w", err)
	}
	meta := DefaultMeta(id)
	data, err := marshalMeta(meta, nil)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(dir, metaFileName), data); err != nil {
		return nil, err
	}
	return s.Load(id)
}

// DeletePack 删除整个素材包目录。
func (s *Store) DeletePack(id string) error {
	dir, err := s.existingPackDir(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("删除素材包失败：%w", err)
	}
	if s.thumbDir != "" {
		_ = os.RemoveAll(filepath.Join(s.thumbDir, thumbPackKey(id)))
	}
	return nil
}

// Load 读取一个素材包的元数据、文件清单与完整校验结果。
func (s *Store) Load(id string) (*PackData, error) {
	dir, err := s.existingPackDir(id)
	if err != nil {
		return nil, err
	}
	metaPath := filepath.Join(dir, metaFileName)
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w：素材包 %s 缺少 meta.json", ErrNotFound, id)
		}
		return nil, fmt.Errorf("读取 meta.json 失败：%w", err)
	}
	meta, _, err := parseMeta(raw)
	if err != nil {
		return nil, err
	}

	files, totalBytes, err := s.listFiles(dir)
	if err != nil {
		return nil, err
	}
	updatedAt := time.Time{}
	if info, statErr := os.Stat(metaPath); statErr == nil {
		updatedAt = info.ModTime()
	}
	return &PackData{
		ID:         id,
		Meta:       meta,
		Files:      files,
		Issues:     Validate(meta, dir, s.dimensions),
		UpdatedAt:  updatedAt,
		TotalBytes: totalBytes,
	}, nil
}

// SaveMeta 校验并原子保存 meta.json。
// 未知顶层字段（含 extra）从磁盘原样保留，除非客户端显式提交了同名键。
func (s *Store) SaveMeta(id string, incoming []byte) (*PackData, error) {
	dir, err := s.existingPackDir(id)
	if err != nil {
		return nil, err
	}
	meta, incomingFields, err := parseMeta(incoming)
	if err != nil {
		return nil, err
	}
	if issues := Validate(meta, dir, s.dimensions); len(issues) > 0 {
		return nil, &ValidationError{Issues: issues}
	}

	existingFields := map[string]json.RawMessage{}
	metaPath := filepath.Join(dir, metaFileName)
	if raw, readErr := os.ReadFile(metaPath); readErr == nil {
		if _, fields, parseErr := parseMeta(raw); parseErr == nil {
			existingFields = fields
		}
	}

	data, err := marshalMeta(meta, mergePassthrough(existingFields, incomingFields))
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(metaPath, data); err != nil {
		return nil, err
	}
	return s.Load(id)
}

// ValidatePack 只校验，不写入文件。
func (s *Store) ValidatePack(id string) ([]Issue, error) {
	dir, err := s.existingPackDir(id)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, metaFileName))
	if err != nil {
		return nil, fmt.Errorf("读取 meta.json 失败：%w", err)
	}
	meta, _, err := parseMeta(raw)
	if err != nil {
		return nil, err
	}
	return Validate(meta, dir, s.dimensions), nil
}

// listFiles 列出目录里的图片文件（含未被 meta 引用的），并汇总体积。
func (s *Store) listFiles(dir string) ([]ImageFile, int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, fmt.Errorf("读取素材包目录失败：%w", err)
	}
	files := make([]ImageFile, 0, len(entries))
	var total int64
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !IsImageName(name) {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		file := ImageFile{Name: name, Bytes: info.Size(), UpdatedAt: info.ModTime()}
		if width, height, dimErr := s.dimensions(filepath.Join(dir, name)); dimErr == nil {
			file.Width, file.Height = width, height
		}
		total += info.Size()
		files = append(files, file)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, total, nil
}

// dimensions 读取图片尺寸，按 (size, mtime) 缓存，避免重复解码。
func (s *Store) dimensions(path string) (int, int, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, err
	}
	key := path
	s.mu.Lock()
	entry, ok := s.dims[key]
	s.mu.Unlock()
	if ok && entry.size == info.Size() && entry.modNano == info.ModTime().UnixNano() {
		return entry.width, entry.height, entry.err
	}

	width, height, err := readImageConfig(path)
	s.mu.Lock()
	s.dims[key] = dimEntry{size: info.Size(), modNano: info.ModTime().UnixNano(), width: width, height: height, err: err}
	s.mu.Unlock()
	return width, height, err
}

// invalidateDimensions 在文件被改写后清掉尺寸缓存。
func (s *Store) invalidateDimensions(path string) {
	s.mu.Lock()
	delete(s.dims, path)
	s.mu.Unlock()
}

// OriginalPath 返回某张图的"取景原图"缓存路径（不保证存在）。
func (s *Store) OriginalPath(dir, name string) (string, error) {
	stem := stemOf(name)
	if stem == "" {
		return "", fmt.Errorf("%w：文件名无效", ErrBadPath)
	}
	return filepath.Join(dir, editorDataDirName, originalDirName, stem+".webp"), nil
}

// cropStatePath 返回某张图的裁剪记录路径。
func (s *Store) cropStatePath(dir, name string) (string, error) {
	stem := stemOf(name)
	if stem == "" {
		return "", fmt.Errorf("%w：文件名无效", ErrBadPath)
	}
	return filepath.Join(dir, editorDataDirName, cropStateDirName, stem+".json"), nil
}

// CropState 返回上次裁剪的区域；没有记录时返回 nil。
func (s *Store) CropState(packID, name string) (*CropRect, error) {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return nil, err
	}
	path, err := s.cropStatePath(dir, name)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var rect CropRect
	if err := json.Unmarshal(data, &rect); err != nil || rect.Size <= 0 {
		return nil, nil
	}
	return &rect, nil
}

// writeCropState 记录裁剪区域；写失败不影响裁剪本身。
func (s *Store) writeCropState(dir, name string, rect CropRect) {
	path, err := s.cropStatePath(dir, name)
	if err != nil {
		return
	}
	data, err := json.Marshal(rect)
	if err != nil {
		return
	}
	_ = writeFileAtomic(path, append(data, '\n'))
}

func (s *Store) deleteCropState(dir, name string) {
	path, err := s.cropStatePath(dir, name)
	if err != nil {
		return
	}
	_ = os.Remove(path)
}

// fileExists 判断路径是否是存在的普通文件。
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// writeFileAtomic 先写同目录临时文件再 rename，避免中途失败留下半个文件。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录失败：%w", err)
	}
	suffix, err := randomSuffix()
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%s.tmp", filepath.Base(path), suffix))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("写入临时文件失败：%w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("替换文件失败：%w", err)
	}
	return nil
}

// writeStreamAtomic 把 reader 内容原子写入目标路径。
func writeStreamAtomic(path string, r io.Reader) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录失败：%w", err)
	}
	suffix, err := randomSuffix()
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%s.tmp", filepath.Base(path), suffix))
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("创建临时文件失败：%w", err)
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("写入临时文件失败：%w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("写入临时文件失败：%w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("替换文件失败：%w", err)
	}
	return nil
}

// copyBytesAtomic 用于把整份文件字节写回（还原原图）。
func copyBytesAtomic(dst string, data []byte) error {
	return writeFileAtomic(dst, data)
}

func randomSuffix() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("生成临时文件名失败：%w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// thumbPackKey 把包 ID 变成缓存目录名（保留中文，替换分隔符）。
func thumbPackKey(id string) string {
	return SanitizeStem(id)
}
