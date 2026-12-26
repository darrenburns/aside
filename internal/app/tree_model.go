package app

import (
	"path"
	"sort"
	"strings"

	t "github.com/darrenburns/terma"
)

// DiffTreeNodeKind describes what kind of sidebar node is being rendered.
type DiffTreeNodeKind int

const (
	DiffTreeNodeUnknown DiffTreeNodeKind = iota
	DiffTreeNodeDirectory
	DiffTreeNodeFile
)

// DiffTreeNodeData is the tree sidebar model for diff files and directories.
type DiffTreeNodeData struct {
	Name         string
	Path         string
	IsDir        bool
	File         *DiffFile
	Additions    int
	Deletions    int
	TouchedFiles int
	NodeKind     DiffTreeNodeKind
	NodeKey      string
}

type treeBuildNode struct {
	Name         string
	Path         string
	IsDir        bool
	File         *DiffFile
	Additions    int
	Deletions    int
	TouchedFiles int
	Children     map[string]*treeBuildNode
}

func buildDiffTree(files []*DiffFile) (roots []t.TreeNode[DiffTreeNodeData], filePathToTreePath map[string][]int, orderedFilePaths []string) {
	root := &treeBuildNode{
		IsDir:    true,
		Children: map[string]*treeBuildNode{},
	}

	for _, file := range files {
		if file == nil {
			continue
		}
		insertDiffFileIntoTree(root, file)
	}

	aggregateTreeStats(root)
	compactSingleChildDirs(root)
	roots = buildSortedTreeNodes(root.Children)

	filePathToTreePath = map[string][]int{}
	orderedFilePaths = make([]string, 0, len(files))
	walkTreeForFileLookups(roots, nil, filePathToTreePath, &orderedFilePaths)

	return roots, filePathToTreePath, orderedFilePaths
}

func insertDiffFileIntoTree(root *treeBuildNode, file *DiffFile) {
	if root == nil || file == nil {
		return
	}

	filePath := file.DisplayPath
	if filePath == "" {
		filePath = "(unknown file)"
	}

	parts := splitDiffPath(filePath)
	if len(parts) == 0 {
		parts = []string{filePath}
	}

	current := root
	currentPath := ""
	for idx, part := range parts {
		if part == "" {
			continue
		}
		if currentPath == "" {
			currentPath = part
		} else {
			currentPath = path.Join(currentPath, part)
		}

		isDir := idx < len(parts)-1
		// A path can be both a deleted file and a new directory, or the reverse.
		key := part
		if isDir {
			key += "/"
		}
		child := current.Children[key]
		if child == nil {
			child = &treeBuildNode{
				Name:     part,
				Path:     currentPath,
				IsDir:    isDir,
				Children: map[string]*treeBuildNode{},
			}
			if !isDir {
				child.Children = nil
			}
			current.Children[key] = child
		}

		current = child
	}

	current.IsDir = false
	current.File = file
	current.Additions = file.Additions
	current.Deletions = file.Deletions
	current.TouchedFiles = 1
	current.Children = nil
}

func splitDiffPath(filePath string) []string {
	normalized := strings.Trim(filePath, "/")
	if normalized == "" {
		return nil
	}
	rawParts := strings.Split(normalized, "/")
	parts := make([]string, 0, len(rawParts))
	for _, part := range rawParts {
		if part == "" {
			continue
		}
		parts = append(parts, part)
	}
	return parts
}

func aggregateTreeStats(node *treeBuildNode) (additions int, deletions int, touched int) {
	if node == nil {
		return 0, 0, 0
	}
	if !node.IsDir || len(node.Children) == 0 {
		if node.File != nil {
			node.TouchedFiles = 1
		}
		return node.Additions, node.Deletions, node.TouchedFiles
	}

	totalAdds := 0
	totalDels := 0
	totalTouched := 0
	for _, child := range node.Children {
		add, del, touchedCount := aggregateTreeStats(child)
		totalAdds += add
		totalDels += del
		totalTouched += touchedCount
	}

	node.Additions = totalAdds
	node.Deletions = totalDels
	node.TouchedFiles = totalTouched
	return node.Additions, node.Deletions, node.TouchedFiles
}

// compactSingleChildDirs folds chains of single-child directories into one
// "a/b/c" node so deeply nested repos don't waste sidebar rows or indentation.
func compactSingleChildDirs(node *treeBuildNode) {
	if node == nil || !node.IsDir {
		return
	}
	for _, child := range node.Children {
		compactSingleChildDirs(child)
		for child.IsDir && len(child.Children) == 1 {
			var only *treeBuildNode
			for _, grand := range child.Children {
				only = grand
			}
			if !only.IsDir {
				break
			}
			child.Name = child.Name + "/" + only.Name
			child.Path = only.Path
			child.Additions = only.Additions
			child.Deletions = only.Deletions
			child.TouchedFiles = only.TouchedFiles
			child.Children = only.Children
		}
	}
}

type diffFileStatusKind int

const (
	diffFileStatusUnchanged diffFileStatusKind = iota
	diffFileStatusModified
	diffFileStatusAdded
	diffFileStatusDeleted
	diffFileStatusRenamed
)

// diffFileStatus classifies a file in the sidebar for its single-letter badge.
func diffFileStatus(file *DiffFile) (string, diffFileStatusKind) {
	if file == nil {
		return "", diffFileStatusUnchanged
	}
	switch {
	case file.OldPath == "" && file.NewPath != "":
		return "A", diffFileStatusAdded
	case file.NewPath == "" && file.OldPath != "":
		return "D", diffFileStatusDeleted
	case file.OldPath != "" && file.NewPath != "" && file.OldPath != file.NewPath:
		return "R", diffFileStatusRenamed
	case len(file.Hunks) > 0 || file.IsBinary || file.Additions > 0 || file.Deletions > 0 || fileModeChanged(file):
		return "M", diffFileStatusModified
	default:
		return "", diffFileStatusUnchanged
	}
}

// fileModeChanged reports whether Git recorded a permission or type change.
func fileModeChanged(file *DiffFile) bool {
	oldMode, newMode := fileModes(file)
	return oldMode != "" && newMode != "" && oldMode != newMode
}

func fileModes(file *DiffFile) (oldMode, newMode string) {
	for _, line := range file.Headers {
		if mode, ok := strings.CutPrefix(line, "old mode "); ok {
			oldMode = strings.TrimSpace(mode)
		} else if mode, ok := strings.CutPrefix(line, "new mode "); ok {
			newMode = strings.TrimSpace(mode)
		}
	}
	return oldMode, newMode
}

func buildSortedTreeNodes(children map[string]*treeBuildNode) []t.TreeNode[DiffTreeNodeData] {
	if len(children) == 0 {
		return []t.TreeNode[DiffTreeNodeData]{}
	}

	keys := make([]string, 0, len(children))
	for key := range children {
		keys = append(keys, key)
	}

	sort.SliceStable(keys, func(i, j int) bool {
		left := children[keys[i]]
		right := children[keys[j]]

		if left.IsDir != right.IsDir {
			return left.IsDir && !right.IsDir
		}
		leftName := strings.ToLower(left.Name)
		rightName := strings.ToLower(right.Name)
		if leftName == rightName {
			return left.Name < right.Name
		}
		return leftName < rightName
	})

	nodes := make([]t.TreeNode[DiffTreeNodeData], 0, len(keys))
	for _, key := range keys {
		child := children[key]
		nodeKind := DiffTreeNodeFile
		nodeKey := "file::" + child.Path
		if child.IsDir {
			nodeKind = DiffTreeNodeDirectory
			nodeKey = "dir::" + child.Path
		}
		treeNode := t.TreeNode[DiffTreeNodeData]{
			Data: DiffTreeNodeData{
				Name:         child.Name,
				Path:         child.Path,
				IsDir:        child.IsDir,
				File:         child.File,
				Additions:    child.Additions,
				Deletions:    child.Deletions,
				TouchedFiles: child.TouchedFiles,
				NodeKind:     nodeKind,
				NodeKey:      nodeKey,
			},
		}
		if child.IsDir {
			treeNode.Children = buildSortedTreeNodes(child.Children)
		} else {
			treeNode.Children = []t.TreeNode[DiffTreeNodeData]{}
		}
		nodes = append(nodes, treeNode)
	}

	return nodes
}

func walkTreeForFileLookups(nodes []t.TreeNode[DiffTreeNodeData], parentPath []int, filePathToTreePath map[string][]int, orderedFilePaths *[]string) {
	for idx, node := range nodes {
		path := append(clonePath(parentPath), idx)
		if node.Data.IsDir {
			walkTreeForFileLookups(node.Children, path, filePathToTreePath, orderedFilePaths)
			continue
		}
		if node.Data.Path == "" {
			continue
		}
		filePathToTreePath[node.Data.Path] = clonePath(path)
		*orderedFilePaths = append(*orderedFilePaths, node.Data.Path)
	}
}

func collectDirTreePaths(roots []t.TreeNode[DiffTreeNodeData]) map[string][]int {
	dirPaths := map[string][]int{}
	var walk func(nodes []t.TreeNode[DiffTreeNodeData], parent []int)
	walk = func(nodes []t.TreeNode[DiffTreeNodeData], parent []int) {
		for idx, node := range nodes {
			tp := append(clonePath(parent), idx)
			if node.Data.IsDir {
				if node.Data.Path != "" {
					dirPaths[node.Data.Path] = clonePath(tp)
				}
				walk(node.Children, tp)
			}
		}
	}
	walk(roots, nil)
	return dirPaths
}

func clonePath(path []int) []int {
	if len(path) == 0 {
		return nil
	}
	cloned := make([]int, len(path))
	copy(cloned, path)
	return cloned
}
