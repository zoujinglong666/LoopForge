package engine

import (
	"fmt"
	"strings"

	"agentflow/internal/domain"
)

// reviewCommentsFeedback renders structured review items into the rework
// feedback handed to the target agent. Stable IDs let the reviewer and the
// agent refer to each item on later rounds.
func reviewCommentsFeedback(comments []domain.ReviewComment) string {
	if len(comments) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("代码评审项（请逐条修改，并在节点输出/实现报告中逐条说明每项如何处理）：\n")
	for _, c := range comments {
		side := "新"
		if c.Side == "old" {
			side = "原"
		}
		rangeLabel := fmt.Sprintf("第 %d 行", c.EndLine)
		if c.StartLine > 0 && c.EndLine > 0 && c.StartLine != c.EndLine {
			rangeLabel = fmt.Sprintf("第 %d-%d 行", c.StartLine, c.EndLine)
		}
		fmt.Fprintf(&b, "- [%s] `%s` %s%s：%s\n", c.ID, c.File, side, rangeLabel, strings.TrimSpace(c.Text))
		if snippet := strings.TrimSpace(c.Code); snippet != "" {
			lines := strings.Split(snippet, "\n")
			if len(lines) > 4 {
				lines = lines[:4]
			}
			fmt.Fprintf(&b, "  选中代码：`%s`\n", strings.TrimSpace(strings.Join(lines, " ")))
		}
	}
	b.WriteString("\n处理结果请保留以上评审项编号（如 [review-...]），方便评审人逐条确认。")
	return b.String()
}
