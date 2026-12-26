package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// long: 换盘后重启必须把旧下载根目录下的分集、全集和任务 ID 一起改写，
// 否则旧剧集无法播放、无法删除，Emby 同步也会一直报"本地合并文件不存在"。
func TestLoadStateRelocatesTasksAfterOutputDirectoryMoved(t *testing.T) {
	app, _, first, second, merged := deleteFixture(t)
	oldDir := filepath.Dir(first)
	marker := filepath.Join(oldDir, ".drama-id")
	if err := os.WriteFile(marker, []byte(historyFixtureDramaID), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.saveStateLocked(); err != nil {
		t.Fatal(err)
	}
	oldID := app.tasks["episode-1"].ID

	newRoot := t.TempDir()
	newDir := filepath.Join(newRoot, filepath.Base(oldDir))
	if err := os.MkdirAll(newDir, 0755); err != nil {
		t.Fatal(err)
	}
	// long: 先按运维实际搬迁的方式把文件整目录挪走，再让服务带着新根目录重启。
	for _, path := range []string{first, second, merged, marker} {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(newDir, filepath.Base(path)), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(oldDir); err != nil {
		t.Fatal(err)
	}

	cfg := app.cfg
	cfg.OutputDir = newRoot
	restored := &UIApp{cfg: cfg, statePath: app.statePath, tasks: map[string]*UITask{}, merges: map[string]*UIMergeState{}}
	restored.loadState()
	if len(restored.tasks) != 2 {
		t.Fatalf("迁移后任务数量错误：%d", len(restored.tasks))
	}
	for _, task := range restored.tasks {
		if filepath.Dir(task.Path) != newDir {
			t.Fatal("分集路径没有改写到新下载目录", task.Path)
		}
		if task.Path != task.Source.OutPath {
			t.Fatal("分集任务源路径与新路径不一致", task.Path, task.Source.OutPath)
		}
		if task.ID != uiTaskID(task.Path) || restored.tasks[task.ID] != task {
			t.Fatal("任务 ID 没有跟随新路径重建", task.ID)
		}
		if _, err := os.Lstat(task.Path); err != nil {
			t.Fatal("改写后的分集文件不可用", task.Path, err)
		}
	}
	if restored.tasks[oldID] != nil {
		t.Fatal("旧任务 ID 仍留在索引中")
	}
	merge := restored.merges[historyFixtureDramaID]
	if merge == nil || filepath.Dir(merge.OutputPath) != newDir {
		t.Fatal("全集路径没有改写到新下载目录", merge)
	}
	if len(restored.taskOrder) != 2 {
		t.Fatalf("任务顺序丢失：%v", restored.taskOrder)
	}
	for _, id := range restored.taskOrder {
		if restored.tasks[id] == nil {
			t.Fatal("任务顺序仍引用旧 ID", id)
		}
	}
	if restored.cfg.OutputDir != newRoot {
		t.Fatal("运行时下载目录被改写", restored.cfg.OutputDir)
	}
}

// long: 新目录里没有同名文件时不能凭空改路径，否则录制中的任务会指向不存在的文件。
func TestLoadStateKeepsTasksWhenTargetFileMissing(t *testing.T) {
	app, _, first, _, merged := deleteFixture(t)
	oldDir := filepath.Dir(first)
	if err := os.WriteFile(filepath.Join(oldDir, ".drama-id"), []byte(historyFixtureDramaID), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.saveStateLocked(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(oldDir); err != nil {
		t.Fatal(err)
	}
	newRoot := t.TempDir()
	cfg := app.cfg
	cfg.OutputDir = newRoot
	restored := &UIApp{cfg: cfg, statePath: app.statePath, tasks: map[string]*UITask{}, merges: map[string]*UIMergeState{}}
	restored.loadState()
	for _, task := range restored.tasks {
		if task.Path != filepath.Join(filepath.Dir(first), filepath.Base(task.Path)) {
			t.Fatal("目标文件缺失时仍改写了任务路径", task.Path)
		}
	}
	if restored.merges[historyFixtureDramaID].OutputPath != merged {
		t.Fatal("目标文件缺失时仍改写了全集路径", restored.merges[historyFixtureDramaID].OutputPath)
	}
}

// long: 新目录里同名剧集目录的 .drama-id 属于别的剧时，绝不能把外部文件纳入本剧管理。
func TestLoadStateRejectsRelocationForForeignDramaDirectory(t *testing.T) {
	app, _, first, second, merged := deleteFixture(t)
	oldDir := filepath.Dir(first)
	if err := os.WriteFile(filepath.Join(oldDir, ".drama-id"), []byte(historyFixtureDramaID), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.saveStateLocked(); err != nil {
		t.Fatal(err)
	}
	newRoot := t.TempDir()
	newDir := filepath.Join(newRoot, filepath.Base(oldDir))
	if err := os.MkdirAll(newDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, ".drama-id"), []byte("hongguo:another-drama"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{first, second, merged} {
		if err := os.WriteFile(filepath.Join(newDir, filepath.Base(path)), []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(oldDir); err != nil {
		t.Fatal(err)
	}
	cfg := app.cfg
	cfg.OutputDir = newRoot
	restored := &UIApp{cfg: cfg, statePath: app.statePath, tasks: map[string]*UITask{}, merges: map[string]*UIMergeState{}}
	restored.loadState()
	for _, task := range restored.tasks {
		if strings.HasPrefix(task.Path, newRoot) {
			t.Fatal("剧集标记不匹配仍改写了任务路径", task.Path)
		}
	}
	if strings.HasPrefix(restored.merges[historyFixtureDramaID].OutputPath, newRoot) {
		t.Fatal("剧集标记不匹配仍改写了全集路径")
	}
}
