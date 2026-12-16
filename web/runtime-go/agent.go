package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

// 本地演示 agent 的规则逻辑，与 web/server/mock-agent.ts 保持一致，
// 方便在 Node runtime 与 Go runtime 之间切换时得到相同体验。

var (
	quotedRe         = regexp.MustCompile(`「([^」]+)」|“([^”]+)”|《([^》]+)》|"([^"]+)"`)
	addVerbRe        = regexp.MustCompile(`^(请|帮我|麻烦|给我)?\s*(添加|新增|创建|新建|加)\s*(一个|一条|个)?\s*`)
	priorityPrefixRe = regexp.MustCompile(`^(高|中|低)?\s*优先级\s*`)
	taskPrefixRe     = regexp.MustCompile(`^(的)?\s*(任务|待办事项|待办)\s*[:：]?\s*`)
	trailingPunctRe  = regexp.MustCompile(`[。.!！?？]+$`)
	markTargetRe     = regexp.MustCompile(`(?:把|将)\s*(.+?)\s*(?:标记为|标记成|设为|改为|置为)`)
	actionTargetRe   = regexp.MustCompile(`(?:完成|删除|移除|去掉)\s*(.+?)(?:这个|这条|该)?(?:任务|待办)?[。.!！]*$`)

	reGreeting = regexp.MustCompile(`^(?i)(你好|您好|hi|hello|嗨|在吗)`)
	reSummary  = regexp.MustCompile(`总结|进度|概况|哪些任务|任务列表|有什么任务|现在.*任务`)
	reAdd      = regexp.MustCompile(`添加|新增|创建|新建`)
	reTaskWord = regexp.MustCompile(`任务|待办`)
	reCleanup  = regexp.MustCompile(`清理|清除|清空`)
	reComplete = regexp.MustCompile(`完成`)
	reDelete   = regexp.MustCompile(`删除|移除|去掉`)
	reHighPrio = regexp.MustCompile(`高优先级|高优先|紧急|important|high`)
	reLowPrio  = regexp.MustCompile(`低优先级|低优先|low`)
)

type plannedToolCall struct {
	Name string
	Args map[string]any
}

func newID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return prefix + "-fallback"
	}
	return prefix + "-" + hex.EncodeToString(b)
}

func extractQuoted(text string) string {
	m := quotedRe.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	for _, group := range m[1:] {
		if trimmed := strings.TrimSpace(group); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func detectPriority(text string) string {
	if reHighPrio.MatchString(text) && !strings.Contains(text, "不高") {
		return "high"
	}
	if reLowPrio.MatchString(text) {
		return "low"
	}
	return "medium"
}

func extractAddedTitle(text string) string {
	if quoted := extractQuoted(text); quoted != "" {
		return quoted
	}
	cleaned := addVerbRe.ReplaceAllString(text, "")
	cleaned = priorityPrefixRe.ReplaceAllString(cleaned, "")
	cleaned = taskPrefixRe.ReplaceAllString(cleaned, "")
	cleaned = trailingPunctRe.ReplaceAllString(cleaned, "")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return strings.TrimSpace(text)
	}
	return cleaned
}

func extractTargetTitle(text string) string {
	if quoted := extractQuoted(text); quoted != "" {
		return quoted
	}
	if m := markTargetRe.FindStringSubmatch(text); m != nil && strings.TrimSpace(m[1]) != "" {
		return strings.TrimSpace(m[1])
	}
	if m := actionTargetRe.FindStringSubmatch(text); m != nil && strings.TrimSpace(m[1]) != "" {
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(text)
}

func lastUserText(messages []Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].text()
		}
	}
	return ""
}

func trailingToolMessages(messages []Message) []Message {
	i := len(messages) - 1
	for i >= 0 && messages[i].Role == "tool" {
		i--
	}
	return messages[i+1:]
}

func summarizeToolResults(messages []Message) []string {
	results := make([]string, 0, len(messages))
	for _, message := range messages {
		raw := strings.TrimSpace(message.text())
		var parsed struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil && parsed.Message != "" {
			results = append(results, parsed.Message)
			continue
		}
		if raw == "" {
			raw = "工具已执行"
		}
		results = append(results, raw)
	}
	return results
}

func summarizeTaskContext(context []ContextItem) (string, bool) {
	var entry *ContextItem
	for i := range context {
		if strings.Contains(context[i].Description, "任务清单") {
			entry = &context[i]
			break
		}
	}
	if entry == nil {
		return "", false
	}

	var data struct {
		Tasks []struct {
			Title    string `json:"title"`
			Priority string `json:"priority"`
			Done     bool   `json:"done"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(entry.Value), &data); err != nil {
		return "", false
	}
	if len(data.Tasks) == 0 {
		return "当前任务清单是空的，没有任务。", true
	}

	priorityLabel := map[string]string{"high": "高", "medium": "中", "low": "低"}
	var open, done []string
	for _, task := range data.Tasks {
		title := task.Title
		if title == "" {
			title = "未命名任务"
		}
		if task.Done {
			done = append(done, "- "+title)
		} else {
			label := priorityLabel[task.Priority]
			if label == "" {
				label = "中"
			}
			open = append(open, "- ["+label+"] "+title)
		}
	}

	var b strings.Builder
	b.WriteString("当前任务清单共有 ")
	b.WriteString(itoa(len(data.Tasks)))
	b.WriteString(" 个任务：进行中 ")
	b.WriteString(itoa(len(open)))
	b.WriteString(" 个，已完成 ")
	b.WriteString(itoa(len(done)))
	b.WriteString(" 个。")
	if len(open) > 0 {
		b.WriteString("\n\n进行中：\n")
		b.WriteString(strings.Join(open, "\n"))
	}
	if len(done) > 0 {
		b.WriteString("\n\n已完成：\n")
		b.WriteString(strings.Join(done, "\n"))
	}
	return b.String(), true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func planToolCalls(userText string) []plannedToolCall {
	var calls []plannedToolCall
	quoted := extractQuoted(userText)

	wantsAdd := reAdd.MatchString(userText) && reTaskWord.MatchString(userText)
	wantsCleanup := reCleanup.MatchString(userText)

	if wantsAdd {
		return []plannedToolCall{{
			Name: "add_task",
			Args: map[string]any{
				"title":    extractAddedTitle(userText),
				"priority": detectPriority(userText),
			},
		}}
	}

	// “把 X 标记为完成，然后清理已完成任务”这类组合指令
	if wantsCleanup && reComplete.MatchString(userText) {
		if quoted != "" {
			calls = append(calls, plannedToolCall{
				Name: "complete_task",
				Args: map[string]any{"title": quoted},
			})
		}
		calls = append(calls, plannedToolCall{
			Name: "clear_completed_tasks",
			Args: map[string]any{},
		})
		return calls
	}

	if reDelete.MatchString(userText) {
		return []plannedToolCall{{
			Name: "delete_task",
			Args: map[string]any{"title": extractTargetTitle(userText)},
		}}
	}

	if reComplete.MatchString(userText) {
		return []plannedToolCall{{
			Name: "complete_task",
			Args: map[string]any{"title": extractTargetTitle(userText)},
		}}
	}

	if wantsCleanup {
		return []plannedToolCall{{
			Name: "clear_completed_tasks",
			Args: map[string]any{},
		}}
	}

	return nil
}
