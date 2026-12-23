package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// DesktopBridge exposes native desktop capabilities to the bundled frontend.
// File selection uses the Wails/WebView2 native dialogs instead of HTML file
// inputs, which are unreliable in the frameless WebView2 window and could
// close the application when the dialog was cancelled.
type DesktopBridge struct {
	ctx context.Context
}

type PickedFile struct {
	Name          string `json:"name"`
	ContentBase64 string `json:"contentBase64"`
}

func (b *DesktopBridge) PickImportFiles(kind string) ([]PickedFile, error) {
	if b.ctx == nil {
		return nil, fmt.Errorf("桌面文件对话框尚未就绪")
	}
	var title string
	var filters []runtime.FileFilter
	multiple := false
	maxFiles := 1
	maxEach := int64(10 << 20)
	maxTotal := int64(10 << 20)
	switch kind {
	case "targets":
		title = "选择目标地址文件"
		filters = []runtime.FileFilter{{DisplayName: "地址列表 (*.csv;*.txt;*.tsv;*.xlsx)", Pattern: "*.csv;*.txt;*.tsv;*.xlsx"}}
	case "oids":
		title = "选择 OID 列表文件"
		filters = []runtime.FileFilter{{DisplayName: "OID 列表 (*.csv;*.txt;*.tsv;*.xlsx)", Pattern: "*.csv;*.txt;*.tsv;*.xlsx"}}
	case "mib":
		title = "选择 MIB 文件（可多选）"
		filters = []runtime.FileFilter{{DisplayName: "MIB 文件 (*.mib;*.txt;*.my;*.smi)", Pattern: "*.mib;*.txt;*.my;*.smi"}}
		multiple = true
		maxFiles = 20
		maxTotal = 20 << 20
	default:
		return nil, fmt.Errorf("未知的导入类型: %s", kind)
	}

	options := runtime.OpenDialogOptions{Title: title, Filters: filters}
	var paths []string
	if multiple {
		selected, err := runtime.OpenMultipleFilesDialog(b.ctx, options)
		if err != nil {
			return nil, fmt.Errorf("打开文件选择对话框失败: %w", err)
		}
		paths = selected
	} else {
		selected, err := runtime.OpenFileDialog(b.ctx, options)
		if err != nil {
			return nil, fmt.Errorf("打开文件选择对话框失败: %w", err)
		}
		if selected != "" {
			paths = []string{selected}
		}
	}
	// Cancelled dialogs are not an error: return an empty list so the UI simply
	// keeps its current state.
	if len(paths) == 0 {
		return []PickedFile{}, nil
	}
	if len(paths) > maxFiles {
		return nil, fmt.Errorf("一次最多选择 %d 个文件", maxFiles)
	}

	files := make([]PickedFile, 0, len(paths))
	var total int64
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("无法读取文件 %s: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s 不是普通文件", path)
		}
		if info.Size() > maxEach {
			return nil, fmt.Errorf("文件 %s 超过 %d MB 上限", info.Name(), maxEach>>20)
		}
		total += info.Size()
		if total > maxTotal {
			return nil, fmt.Errorf("所选文件总大小不能超过 %d MB", maxTotal>>20)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("无法读取文件 %s: %w", path, err)
		}
		files = append(files, PickedFile{
			Name:          info.Name(),
			ContentBase64: base64.StdEncoding.EncodeToString(content),
		})
	}
	return files, nil
}
