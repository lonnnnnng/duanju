package app

import (
	"os"
	"path/filepath"
	"strings"
)

// relocateOutputPathsLocked 在下载根目录变化后，把仍指向旧目录的已下载文件改写到当前下载根目录。
// long: 任务和合并记录保存的是绝对路径；换盘后如果不改写，旧剧集无法播放或删除，Emby 同步也会一直报本地合并文件不存在。
// 只有旧路径已经不存在、新根目录下同剧集目录存在同名普通文件且 .drama-id 归属一致时才改写，避免把外部文件误纳入管理。
func (a *UIApp) relocateOutputPathsLocked(state *uiState) bool {
	if a == nil || state == nil {
		return false
	}
	root, err := filepath.Abs(a.cfg.OutputDir)
	if err != nil || root == "" {
		return false
	}
	changed := false
	if state.OutputDir == "" || !sameDirectory(state.OutputDir, root) {
		state.OutputDir = root
		changed = true
	}
	renames := map[string]string{}
	for _, task := range state.Tasks {
		if task == nil {
			continue
		}
		dramaID := firstNonEmpty(task.DramaID, task.Source.DramaID)
		before := firstNonEmpty(task.Path, task.Source.OutPath)
		if next, ok := relocateOutputPath(root, task.Path, dramaID); ok {
			task.Path = next
			changed = true
		}
		if next, ok := relocateOutputPath(root, task.Source.OutPath, dramaID); ok {
			task.Source.OutPath = next
			changed = true
		}
		after := firstNonEmpty(task.Path, task.Source.OutPath)
		newID := uiTaskID(after)
		for _, oldID := range []string{task.ID, uiTaskID(before)} {
			if oldID != "" && newID != "" && oldID != newID {
				renames[oldID] = newID
			}
		}
		if task.ID != "" && newID != "" && task.ID != newID {
			task.ID = newID
			changed = true
		}
	}
	for _, merge := range state.MergeStates {
		if merge == nil {
			continue
		}
		if next, ok := relocateOutputPath(root, merge.OutputPath, merge.DramaID); ok {
			merge.OutputPath = next
			changed = true
		}
		for index, path := range merge.CleanupPending {
			if next, ok := relocateOutputPath(root, path, merge.DramaID); ok {
				merge.CleanupPending[index] = next
				changed = true
			}
		}
	}
	if len(renames) == 0 {
		return changed
	}
	for index, id := range state.TaskOrder {
		if next, ok := renames[id]; ok {
			state.TaskOrder[index] = next
			changed = true
		}
	}
	for _, automatic := range state.AutoMerges {
		if automatic == nil {
			continue
		}
		for index, id := range automatic.RequiredTaskIDs {
			if next, ok := renames[id]; ok {
				automatic.RequiredTaskIDs[index] = next
				changed = true
			}
		}
	}
	return changed
}

// relocateOutputPath 把旧下载根目录下的一集或一个全集文件映射到新根目录下的同名剧集文件。
func relocateOutputPath(root, path, dramaID string) (string, bool) {
	path = strings.TrimSpace(path)
	if path == "" || dramaID == "" {
		return path, false
	}
	if _, err := os.Lstat(path); err == nil || !os.IsNotExist(err) {
		// long: 旧文件仍在原位时继续使用原路径，迁移由运维完成后再在下次启动时接管。
		return path, false
	}
	clean := filepath.Clean(path)
	folder := filepath.Base(filepath.Dir(clean))
	name := filepath.Base(clean)
	if folder == "." || folder == string(filepath.Separator) || name == "." || name == string(filepath.Separator) {
		return path, false
	}
	candidate := filepath.Join(root, folder, name)
	if candidate == clean {
		return path, false
	}
	info, err := os.Lstat(candidate)
	if err != nil || !info.Mode().IsRegular() {
		return path, false
	}
	marker, err := os.ReadFile(filepath.Join(root, folder, ".drama-id"))
	if err != nil || strings.TrimSpace(string(marker)) != dramaID {
		return path, false
	}
	return candidate, true
}
