package desktop

import (
	"strings"

	"github.com/egoist/mygo"
)

// FileDialog implements app.FileDialog with mygo's native file pickers.
type FileDialog struct{}

// NewFileDialog returns the native file picker implementation.
func NewFileDialog() *FileDialog { return &FileDialog{} }

func filterName(ext string) string {
	switch strings.ToLower(ext) {
	case "json":
		return "JSON"
	case "md":
		return "Markdown"
	default:
		return "文件"
	}
}

// Save asks where to save a file.
func (d *FileDialog) Save(title, defaultName, ext, message string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       title,
		DefaultPath: defaultName,
		Filters:     []mygo.FileFilter{{Name: filterName(ext), Extensions: []string{ext}}},
		Message:     message,
	})
}

// Open asks for a file to read.
func (d *FileDialog) Open(title, ext string) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   title,
		Filters: []mygo.FileFilter{{Name: filterName(ext), Extensions: []string{ext}}},
	})
}
