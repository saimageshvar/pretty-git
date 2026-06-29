package ui

import "github.com/sai/pretty-git/internal/git"

// TreeNode is one row of a rendered branch tree: a branch plus its pre-built
// box-drawing prefix (e.g. "│  ├─ ") and nesting depth (0 = root).
type TreeNode struct {
	Branch     git.Branch
	TreePrefix string
	Depth      int
}

// BuildBranchTree returns local branches as a DFS-ordered tree with box-drawing
// connectors derived from each branch's pgit-parent. If exclude is non-empty,
// that branch is omitted and any children are reparented to the root. Remote
// branches are ignored. This is the single source of the tree layout shared by
// the branch list, checkout/edit pickers, and `pgit list`.
func BuildBranchTree(branches []git.Branch, exclude string) []TreeNode {
	nameToIdx := make(map[string]int)
	for i, b := range branches {
		if !b.IsRemote && b.Name != exclude {
			nameToIdx[b.Name] = i
		}
	}

	children := make(map[string][]git.Branch)
	for _, b := range branches {
		if b.IsRemote || b.Name == exclude {
			continue
		}
		if b.Parent != "" && b.Parent != exclude {
			if _, ok := nameToIdx[b.Parent]; ok {
				children[b.Parent] = append(children[b.Parent], b)
				continue
			}
		}
		children[""] = append(children[""], b)
	}

	var result []TreeNode

	var dfs func(parentName string, isLastAtDepth []bool)
	dfs = func(parentName string, isLastAtDepth []bool) {
		kids := children[parentName]
		for i, b := range kids {
			isLast := i == len(kids)-1
			depth := len(isLastAtDepth)

			prefix := ""
			for d := 0; d < depth; d++ {
				if isLastAtDepth[d] {
					prefix += "   "
				} else {
					prefix += "│  "
				}
			}
			if isLast {
				prefix += "└─ "
			} else {
				prefix += "├─ "
			}

			result = append(result, TreeNode{Branch: b, TreePrefix: prefix, Depth: depth})

			next := make([]bool, depth+1)
			copy(next, isLastAtDepth)
			next[depth] = isLast
			dfs(b.Name, next)
		}
	}

	dfs("", []bool{})
	return result
}
