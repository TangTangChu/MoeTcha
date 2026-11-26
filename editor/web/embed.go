// Package editorweb 提供编辑器前端产物。
package editorweb

import (
	"errors"
	"io/fs"
)

//go:generate pnpm install
//go:generate pnpm build

// ErrNotBuilt 表示当前二进制没有包含前端产物。
var ErrNotBuilt = errors.New("编辑器前端未构建")

// Assets 返回前端产物的根目录。
// 使用 `-tags webassets` 构建且 dist 已生成时返回嵌入文件系统，
// 否则返回 ErrNotBuilt。
func Assets() (fs.FS, error) {
	return assets()
}
