package shared

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// MergeMCP replaces matching entries and can retain the destination's status field.
func MergeMCP(existing, mapped map[string]json.RawMessage, statusField string, preserveStatus bool) error {
	for name, entry := range mapped {
		if previous, exists := existing[name]; preserveStatus && exists {
			var old map[string]json.RawMessage
			if json.Unmarshal(previous, &old) == nil && old != nil {
				status := old[statusField]
				switch string(status) {
				case "", "true", "false":
					var fields map[string]json.RawMessage
					if err := json.Unmarshal(entry, &fields); err != nil || fields == nil {
						return fmt.Errorf("mapped MCP server %q: expected JSON object: %v", name, err)
					}
					if status == nil {
						delete(fields, statusField)
					} else {
						fields[statusField] = status
					}
					var err error
					entry, err = json.Marshal(fields)
					if err != nil {
						return fmt.Errorf("encode MCP server %q: %w", name, err)
					}
				}
			}
		}
		existing[name] = entry
	}
	return nil
}

func WriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return WriteConfig(path, append(data, '\n'))
}

func WriteConfig(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".resync-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, os.ErrPermission) {
			if _, statErr := os.Stat(path); statErr == nil {
				return OverwriteExisting(path, data)
			}
		}
		return err
	}
	return nil
}

// OverwriteExisting handles Windows programs that open a config file without
// sharing delete access. Keep a copy so a failed in-place write can be restored.
func OverwriteExisting(path string, data []byte) error {
	original, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read existing file before overwrite: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("open existing file for overwrite (close other programs using it if locked): %w", err)
	}
	write := func(contents []byte) error {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, err := file.Write(contents); err != nil {
			return err
		}
		if err := file.Truncate(int64(len(contents))); err != nil {
			return err
		}
		return file.Sync()
	}
	if err := write(data); err != nil {
		if restoreErr := write(original); restoreErr != nil {
			file.Close()
			return fmt.Errorf("overwrite %s: %w; restore failed: %v", path, err, restoreErr)
		}
		file.Close()
		return fmt.Errorf("overwrite %s: %w (original restored)", path, err)
	}
	return file.Close()
}

// JSONC removes comments and trailing commas without touching quoted strings.
func JSONC(data []byte) []byte {
	out := make([]byte, 0, len(data))
	quoted, escaped := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if quoted {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		if c == '"' {
			quoted = true
		} else if c == '/' && i+1 < len(data) && data[i+1] == '/' {
			out = append(out, ' ')
			i += 2
			for i < len(data) && data[i] != '\n' && data[i] != '\r' {
				i++
			}
			if i < len(data) {
				out = append(out, data[i])
			}
			continue
		} else if c == '/' && i+1 < len(data) && data[i+1] == '*' {
			out = append(out, ' ')
			i += 2
			for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
				if data[i] == '\n' || data[i] == '\r' {
					out = append(out, data[i])
				}
				i++
			}
			if i+1 < len(data) {
				i++
			}
			continue
		}
		out = append(out, c)
	}
	clean := make([]byte, 0, len(out))
	quoted, escaped = false, false
	for i, c := range out {
		if quoted {
			clean = append(clean, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		if c == '"' {
			quoted = true
		} else if c == ',' {
			j := i + 1
			for j < len(out) && (out[j] == ' ' || out[j] == '\t' || out[j] == '\r' || out[j] == '\n') {
				j++
			}
			if j < len(out) && (out[j] == '}' || out[j] == ']') {
				continue
			}
		}
		clean = append(clean, c)
	}
	return clean
}
