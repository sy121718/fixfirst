package ui

import "strings"

// promptDiffLine 是一行提示词差异；Kind 为 ' ' 相同、'+' 新增、'-' 删除。
type promptDiffLine struct {
	Kind byte
	Text string
}

// promptDiff 对提示词做按行比较；行数过大时退化为前缀/后缀标记，避免二次方内存。
func promptDiff(oldText, newText string) []promptDiffLine {
	oldLines := strings.Split(oldText, "\n")
	newLines := strings.Split(newText, "\n")
	const maxCells = 250000
	if len(oldLines)*len(newLines) > maxCells {
		diff := make([]promptDiffLine, 0, len(oldLines)+len(newLines))
		for _, line := range oldLines {
			diff = append(diff, promptDiffLine{Kind: '-', Text: line})
		}
		for _, line := range newLines {
			diff = append(diff, promptDiffLine{Kind: '+', Text: line})
		}
		return diff
	}
	dp := make([][]int, len(oldLines)+1)
	for i := range dp {
		dp[i] = make([]int, len(newLines)+1)
	}
	for i := len(oldLines) - 1; i >= 0; i-- {
		for j := len(newLines) - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	diff := make([]promptDiffLine, 0, len(oldLines)+len(newLines))
	i, j := 0, 0
	for i < len(oldLines) && j < len(newLines) {
		switch {
		case oldLines[i] == newLines[j]:
			diff = append(diff, promptDiffLine{Kind: ' ', Text: oldLines[i]})
			i, j = i+1, j+1
		case dp[i+1][j] >= dp[i][j+1]:
			diff = append(diff, promptDiffLine{Kind: '-', Text: oldLines[i]})
			i++
		default:
			diff = append(diff, promptDiffLine{Kind: '+', Text: newLines[j]})
			j++
		}
	}
	for ; i < len(oldLines); i++ {
		diff = append(diff, promptDiffLine{Kind: '-', Text: oldLines[i]})
	}
	for ; j < len(newLines); j++ {
		diff = append(diff, promptDiffLine{Kind: '+', Text: newLines[j]})
	}
	return diff
}
