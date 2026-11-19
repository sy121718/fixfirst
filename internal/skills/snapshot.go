package skills

import (
	"sort"
	"time"
)

// Snapshot 是一个 Skill 包的版本快照。快照在加载时生成，用于运行期回放与审计；
// 任务执行只引用快照，不重新读取可变文件。
type Snapshot struct {
	// Name 是包名。
	Name string `json:"name"`
	// Version 是快照版本。
	Version string `json:"version"`
	// Hash 是包内容 hash。
	Hash string `json:"hash"`
	// Files 是文件摘要清单副本，按路径排序。
	Files []File `json:"files"`
	// TakenAt 是快照生成时间。
	TakenAt time.Time `json:"takenAt"`
}

// TakeSnapshot 从已加载的包生成不可变快照。
func TakeSnapshot(pkg SkillPackage) Snapshot {
	files := append([]File(nil), pkg.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return Snapshot{
		Name:    pkg.Name,
		Version: pkg.Version,
		Hash:    pkg.Hash,
		Files:   files,
		TakenAt: time.Now().UTC(),
	}
}

// SnapshotDiff 描述两次快照之间的文件级变化。
type SnapshotDiff struct {
	// Added 是新增文件路径。
	Added []string `json:"added,omitempty"`
	// Removed 是删除文件路径。
	Removed []string `json:"removed,omitempty"`
	// ChangedFiles 是内容变化的文件路径。
	ChangedFiles []string `json:"changedFiles,omitempty"`
	// HashChanged 报告包整体 hash 是否变化。
	HashChanged bool `json:"hashChanged"`
	// VersionChanged 报告版本字符串是否变化。
	VersionChanged bool `json:"versionChanged"`
}

// Changed 报告快照之间是否存在任何差异。
func (d SnapshotDiff) Changed() bool {
	return d.HashChanged || d.VersionChanged ||
		len(d.Added) > 0 || len(d.Removed) > 0 || len(d.ChangedFiles) > 0
}

// DiffSnapshots 比较两份快照。文件变化必须被检测，不得只比较包 hash。
func DiffSnapshots(before, after Snapshot) SnapshotDiff {
	diff := SnapshotDiff{
		HashChanged:    before.Hash != after.Hash,
		VersionChanged: before.Version != after.Version,
	}
	beforeFiles := make(map[string]string, len(before.Files))
	for _, file := range before.Files {
		beforeFiles[file.Path] = file.SHA256
	}
	afterFiles := make(map[string]string, len(after.Files))
	for _, file := range after.Files {
		afterFiles[file.Path] = file.SHA256
	}
	for path, sum := range afterFiles {
		old, ok := beforeFiles[path]
		if !ok {
			diff.Added = append(diff.Added, path)
			continue
		}
		if old != sum {
			diff.ChangedFiles = append(diff.ChangedFiles, path)
		}
	}
	for path := range beforeFiles {
		if _, ok := afterFiles[path]; !ok {
			diff.Removed = append(diff.Removed, path)
		}
	}
	sort.Strings(diff.Added)
	sort.Strings(diff.Removed)
	sort.Strings(diff.ChangedFiles)
	return diff
}
