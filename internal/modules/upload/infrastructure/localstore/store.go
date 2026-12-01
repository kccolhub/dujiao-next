package localstore

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/dujiao-next/internal/modules/upload/contract"
)

// Store 将上传文件写入本地 uploads 目录。
type Store struct {
	root string
}

var _ contract.Store = (*Store)(nil)

// New 创建本地文件存储适配器。
func New(root string) *Store {
	if root == "" {
		panic("upload local store: root is empty")
	}
	return &Store{root: root}
}

// Save 保存文件并返回公开访问 URL。
func (s *Store) Save(input contract.StoreInput) (contract.SavedFile, error) {
	directory := filepath.Join(s.root, input.Scene, input.Year, input.Month)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return contract.SavedFile{}, err
	}
	path := filepath.Join(directory, input.Filename)
	destination, err := os.Create(path)
	if err != nil {
		return contract.SavedFile{}, err
	}
	if _, err := io.Copy(destination, input.Source); err != nil {
		_ = destination.Close()
		return contract.SavedFile{}, err
	}
	if err := destination.Close(); err != nil {
		return contract.SavedFile{}, err
	}
	return contract.SavedFile{URL: fmt.Sprintf("/uploads/%s/%s/%s/%s", input.Scene, input.Year, input.Month, input.Filename)}, nil
}
