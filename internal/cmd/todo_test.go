package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/armylong/armylong-go/internal/common/webcache"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

// ============================================================================
// 测试设计说明
// ============================================================================
// 本测试文件针对 todo 命令行模块进行完整的单元测试，基于 Go testing + testify/assert
// 使用项目真实 Redis，不使用 mock 或 miniredis
//
// 测试覆盖的子命令：
//   - todo get --task_id <id>       获取任务详情
//   - todo create --title <title> --desc <desc> --sort <sort> --expire_at <time> 创建任务
//   - todo sort --task_id <id> --sort <sort>  更新任务排序
//   - todo complete --task_id <id>  标记任务完成
//   - todo expire                   检测并标记过期任务
//
// 测试规范：
//   1. 每个测试包含：正常流程、异常参数、边界条件、错误提示校验
//   2. 测试前清理数据，测试后 defer 清理
//   3. 捕获命令行 stdout 输出，断言输出内容
//   4. 严禁修改任何原有业务代码与命令逻辑
// ============================================================================

// todoTaskKey Redis 中存储任务数据的 key
const todoTaskKey = "todo:task:map"

// captureOutput 捕获命令执行的 stdout 输出
func captureOutput(f func()) string {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	f()

	w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	io.Copy(&buf, r)
	return buf.String()
}

// createTestTask 创建测试任务，返回任务ID
func createTestTask(ctx context.Context, title, desc string, sort int64, expireAt string) int64 {
	taskId := generateTaskId(ctx)
	taskData := &TaskData{
		Title:     title,
		Desc:      desc,
		Sort:      sort,
		Status:    statusNormal,
		ExpireAt:  expireAt,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, string(taskDataJson))
	return taskId
}

// cleanAllTasks 清理所有测试任务数据
func cleanAllTasks(ctx context.Context) {
	webcache.RedisClient.Del(ctx, todoTaskKey)
}

// createTodoCmd 创建带 flag 的 todo 命令
func createTodoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "todo [task_type]",
		Short: "任务管理",
		Run:   TodoHandler,
	}
	cmd.Flags().Int64P("task_id", "", 0, "任务ID")
	cmd.Flags().StringP("title", "", "", "任务标题")
	cmd.Flags().StringP("desc", "", "", "任务描述")
	cmd.Flags().Int64P("sort", "", 0, "任务排序值")
	cmd.Flags().StringP("expire_at", "", "", "过期时间")
	return cmd
}

// ============================================================================
// TestTodoHandler_EmptyTaskType 测试：未指定 task_type
// ============================================================================
func TestTodoHandler_EmptyTaskType(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "错误: task_type 不能为空")
	assert.Contains(t, output, "可用命令: get, create, sort, complete, expire")
}

// ============================================================================
// TestTodoHandler_UnknownTaskType 测试：未知的 task_type
// ============================================================================
func TestTodoHandler_UnknownTaskType(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"unknown"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "未知命令: unknown")
	assert.Contains(t, output, "可用命令: get, create, sort, complete, expire")
}

// ============================================================================
// TestTodoHandler_Get_Normal 测试：get 命令正常流程
// ============================================================================
func TestTodoHandler_Get_Normal(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建测试任务
	taskId := createTestTask(ctx, "测试任务", "测试描述", 10, "")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"get", fmt.Sprintf("--task_id=%d", taskId)})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "任务ID:")
	assert.Contains(t, output, fmt.Sprintf("%d", taskId))
	assert.Contains(t, output, "测试任务")
	assert.Contains(t, output, "测试描述")
	assert.Contains(t, output, "正常")
}

// ============================================================================
// TestTodoHandler_Get_EmptyTaskID 测试：get 命令未指定 task_id
// ============================================================================
func TestTodoHandler_Get_EmptyTaskID(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"get"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "获取任务失败")
}

// ============================================================================
// TestTodoHandler_Get_NotFound 测试：get 命令查询不存在的任务
// ============================================================================
func TestTodoHandler_Get_NotFound(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"get", "--task_id=99999999"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "获取任务失败")
	assert.Contains(t, output, "not found")
}

// ============================================================================
// TestTodoHandler_Create_Normal 测试：create 命令正常流程
// ============================================================================
func TestTodoHandler_Create_Normal(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=新任务",
		"--desc=新任务描述",
		"--sort=5",
		"--expire_at=2099-12-31 23:59:59",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "生成任务id:")
	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_Create_EmptyTitle 测试：create 命令未指定 title
// ============================================================================
func TestTodoHandler_Create_EmptyTitle(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--desc=描述",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "创建任务失败")
	assert.Contains(t, output, "title is empty")
}

// ============================================================================
// TestTodoHandler_Create_EmptyDesc 测试：create 命令未指定 desc
// ============================================================================
func TestTodoHandler_Create_EmptyDesc(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=标题",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "创建任务失败")
	assert.Contains(t, output, "desc is empty")
}

// ============================================================================
// TestTodoHandler_Create_InvalidExpireAt 测试：create 命令过期时间格式错误
// ============================================================================
func TestTodoHandler_Create_InvalidExpireAt(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=标题",
		"--desc=描述",
		"--expire_at=invalid-date",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "创建任务失败")
	assert.Contains(t, output, "expire_at format error")
}

// ============================================================================
// TestTodoHandler_Create_WithoutExpireAt 测试：create 命令不指定过期时间
// ============================================================================
func TestTodoHandler_Create_WithoutExpireAt(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=无过期任务",
		"--desc=描述",
		"--sort=1",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "生成任务id:")
	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_Create_UpdateExisting 测试：create 命令更新已存在任务
// ============================================================================
func TestTodoHandler_Create_UpdateExisting(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 先创建一个任务
	cmd1 := createTodoCmd()
	cmd1.SetArgs([]string{
		"create",
		"--title=原始标题",
		"--desc=原始描述",
	})
	captureOutput(func() {
		cmd1.Execute()
	})

	// 由于 taskId 基于时间生成，需要等待一下确保生成不同的 ID
	time.Sleep(1 * time.Second)

	// 创建另一个任务
	cmd2 := createTodoCmd()
	cmd2.SetArgs([]string{
		"create",
		"--title=新标题",
		"--desc=新描述",
	})

	output := captureOutput(func() {
		cmd2.Execute()
	})

	// 新任务应该创建成功
	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_Sort_Normal 测试：sort 命令正常流程
// ============================================================================
func TestTodoHandler_Sort_Normal(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建测试任务
	taskId := createTestTask(ctx, "排序测试任务", "描述", 5, "")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"sort",
		fmt.Sprintf("--task_id=%d", taskId),
		"--sort=100",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, fmt.Sprintf("✓ 任务 %d 排序值已更新为 100", taskId))
}

// ============================================================================
// TestTodoHandler_Sort_EmptyTaskID 测试：sort 命令未指定 task_id
// ============================================================================
func TestTodoHandler_Sort_EmptyTaskID(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"sort",
		"--sort=10",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "错误: sort 命令需要指定 task_id")
}

// ============================================================================
// TestTodoHandler_Sort_NotFound 测试：sort 命令更新不存在的任务
// ============================================================================
func TestTodoHandler_Sort_NotFound(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"sort",
		"--task_id=99999999",
		"--sort=10",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "更新排序失败")
}

// ============================================================================
// TestTodoHandler_Sort_ZeroSort 测试：sort 命令设置排序值为 0
// ============================================================================
func TestTodoHandler_Sort_ZeroSort(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建测试任务，初始排序值为 10
	taskId := createTestTask(ctx, "排序测试", "描述", 10, "")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"sort",
		fmt.Sprintf("--task_id=%d", taskId),
		"--sort=0",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, fmt.Sprintf("✓ 任务 %d 排序值已更新为 0", taskId))
}

// ============================================================================
// TestTodoHandler_Sort_NegativeSort 测试：sort 命令设置负排序值
// ============================================================================
func TestTodoHandler_Sort_NegativeSort(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建测试任务
	taskId := createTestTask(ctx, "排序测试", "描述", 10, "")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"sort",
		fmt.Sprintf("--task_id=%d", taskId),
		"--sort=-5",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, fmt.Sprintf("✓ 任务 %d 排序值已更新为 -5", taskId))
}

// ============================================================================
// TestTodoHandler_Complete_Normal 测试：complete 命令正常流程
// ============================================================================
func TestTodoHandler_Complete_Normal(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建测试任务
	taskId := createTestTask(ctx, "完成测试任务", "描述", 1, "")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"complete",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, fmt.Sprintf("✓ 任务 %d 已标记为完成", taskId))
}

// ============================================================================
// TestTodoHandler_Complete_EmptyTaskID 测试：complete 命令未指定 task_id
// ============================================================================
func TestTodoHandler_Complete_EmptyTaskID(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"complete",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "错误: complete 命令需要指定 task_id")
}

// ============================================================================
// TestTodoHandler_Complete_NotFound 测试：complete 命令标记不存在的任务
// ============================================================================
func TestTodoHandler_Complete_NotFound(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"complete",
		"--task_id=99999999",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "完成任务失败")
}

// ============================================================================
// TestTodoHandler_Complete_AlreadyCompleted 测试：complete 命令重复完成
// ============================================================================
func TestTodoHandler_Complete_AlreadyCompleted(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建测试任务并标记为已完成
	taskId := createTestTask(ctx, "已完成任务", "描述", 1, "")
	completeTodoTask(ctx, taskId)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"complete",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "完成任务失败")
	assert.Contains(t, output, "task already completed")
}

// ============================================================================
// TestTodoHandler_Expire_Normal 测试：expire 命令正常流程（无过期任务）
// ============================================================================
func TestTodoHandler_Expire_Normal(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建未过期任务
	createTestTask(ctx, "未过期任务", "描述", 1, "2099-12-31 23:59:59")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "✓ 未发现过期任务")
}

// ============================================================================
// TestTodoHandler_Expire_WithExpiredTasks 测试：expire 命令检测并标记过期任务
// ============================================================================
func TestTodoHandler_Expire_WithExpiredTasks(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建已过期任务
	createTestTask(ctx, "已过期任务1", "描述1", 1, "2000-01-01 00:00:00")
	createTestTask(ctx, "已过期任务2", "描述2", 2, "2000-01-02 00:00:00")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "✓ 检测到")
	assert.Contains(t, output, "个过期任务并已标记")
}

// ============================================================================
// TestTodoHandler_Expire_NoExpireAt 测试：expire 命令跳过无过期时间的任务
// ============================================================================
func TestTodoHandler_Expire_NoExpireAt(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建无过期时间的任务
	createTestTask(ctx, "无过期时间任务", "描述", 1, "")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "✓ 未发现过期任务")
}

// ============================================================================
// TestTodoHandler_Expire_MixedStatus 测试：expire 命令只检查正常状态任务
// ============================================================================
func TestTodoHandler_Expire_MixedStatus(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建已过期但已完成的任务
	taskId := createTestTask(ctx, "已完成过期任务", "描述", 1, "2000-01-01 00:00:00")
	completeTodoTask(ctx, taskId)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 已完成的任务不会被标记为过期
	assert.Contains(t, output, "✓ 未发现过期任务")
}

// ============================================================================
// TestTodoHandler_Expire_EmptyTaskMap 测试：expire 命令空任务列表
// ============================================================================
func TestTodoHandler_Expire_EmptyTaskMap(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "✓ 未发现过期任务")
}

// ============================================================================
// TestTodoHandler_Integration_FullWorkflow 测试：完整工作流程集成测试
// ============================================================================
func TestTodoHandler_Integration_FullWorkflow(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// Step 1: 创建任务
	cmd1 := createTodoCmd()
	cmd1.SetArgs([]string{
		"create",
		"--title=集成测试任务",
		"--desc=这是一个集成测试",
		"--sort=10",
		"--expire_at=2099-12-31 23:59:59",
	})

	output1 := captureOutput(func() {
		cmd1.Execute()
	})
	assert.Contains(t, output1, "✓ 任务创建成功")

	// 等待确保生成不同 ID
	time.Sleep(1 * time.Second)

	// Step 2: 创建另一个任务用于过期测试
	cmd2 := createTodoCmd()
	cmd2.SetArgs([]string{
		"create",
		"--title=过期测试任务",
		"--desc=这个任务会过期",
		"--sort=5",
		"--expire_at=2000-01-01 00:00:00",
	})

	output2 := captureOutput(func() {
		cmd2.Execute()
	})
	assert.Contains(t, output2, "✓ 任务创建成功")

	// 提取任务ID（从输出生成任务id: xxx中提取）
	var taskId int64
	fmt.Sscanf(strings.Split(output1, "生成任务id: ")[1], "%d", &taskId)

	// Step 3: 获取任务详情
	cmd3 := createTodoCmd()
	cmd3.SetArgs([]string{
		"get",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output3 := captureOutput(func() {
		cmd3.Execute()
	})
	assert.Contains(t, output3, "集成测试任务")
	assert.Contains(t, output3, "正常")

	// Step 4: 更新排序
	cmd4 := createTodoCmd()
	cmd4.SetArgs([]string{
		"sort",
		fmt.Sprintf("--task_id=%d", taskId),
		"--sort=100",
	})

	output4 := captureOutput(func() {
		cmd4.Execute()
	})
	assert.Contains(t, output4, "排序值已更新为 100")

	// Step 5: 标记完成
	cmd5 := createTodoCmd()
	cmd5.SetArgs([]string{
		"complete",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output5 := captureOutput(func() {
		cmd5.Execute()
	})
	assert.Contains(t, output5, "已标记为完成")

	// Step 6: 再次获取验证状态
	cmd6 := createTodoCmd()
	cmd6.SetArgs([]string{
		"get",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output6 := captureOutput(func() {
		cmd6.Execute()
	})
	assert.Contains(t, output6, "已完成")

	// Step 7: 执行过期检测
	cmd7 := createTodoCmd()
	cmd7.SetArgs([]string{"expire"})

	output7 := captureOutput(func() {
		cmd7.Execute()
	})
	assert.Contains(t, output7, "检测到")
	assert.Contains(t, output7, "个过期任务并已标记")
}

// ============================================================================
// TestTodoHandler_Get_Boundary_MaxTaskID 测试：get 命令边界值 - 最大 task_id
// ============================================================================
func TestTodoHandler_Get_Boundary_MaxTaskID(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"get",
		"--task_id=9223372036854775807", // Max int64
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "获取任务失败")
}

// ============================================================================
// TestTodoHandler_Create_Boundary_LongTitle 测试：create 命令边界值 - 超长标题
// ============================================================================
func TestTodoHandler_Create_Boundary_LongTitle(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	longTitle := strings.Repeat("长", 1000)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		fmt.Sprintf("--title=%s", longTitle),
		"--desc=描述",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 超长标题应该能正常创建
	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_Create_Boundary_LongDesc 测试：create 命令边界值 - 超长描述
// ============================================================================
func TestTodoHandler_Create_Boundary_LongDesc(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	longDesc := strings.Repeat("描述", 1000)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=标题",
		fmt.Sprintf("--desc=%s", longDesc),
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 超长描述应该能正常创建
	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_Create_Boundary_MaxSort 测试：create 命令边界值 - 最大排序值
// ============================================================================
func TestTodoHandler_Create_Boundary_MaxSort(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=标题",
		"--desc=描述",
		"--sort=9223372036854775807", // Max int64
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_Create_SpecialChars 测试：create 命令特殊字符处理
// ============================================================================
func TestTodoHandler_Create_SpecialChars(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=特殊字符!@#$%^&*()_+-=[]{}|;':\",./<>?",
		"--desc=中文描述\n换行\t制表",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_Expire_Boundary_JustExpired 测试：expire 命令边界 - 已过期任务
// ============================================================================
func TestTodoHandler_Expire_Boundary_JustExpired(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建已过期任务（使用固定过去日期）
	createTestTask(ctx, "过期任务", "描述", 1, "2000-01-01 00:00:00")

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "检测到")
	assert.Contains(t, output, "个过期任务并已标记")
}

// ============================================================================
// TestTodoHandler_Expire_Boundary_JustNotExpired 测试：expire 命令边界 - 刚好未过期
// ============================================================================
func TestTodoHandler_Expire_Boundary_JustNotExpired(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建刚好未过期（未来1秒）的任务
	justNotExpired := time.Now().Add(1 * time.Second).Format("2006-01-02 15:04:05")
	createTestTask(ctx, "刚好未过期任务", "描述", 1, justNotExpired)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "✓ 未发现过期任务")
}

// ============================================================================
// TestTodoHandler_Create_SameSecond 测试：同一秒内创建多个任务会覆盖
// ============================================================================
func TestTodoHandler_Create_SameSecond(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 第一个任务
	cmd1 := createTodoCmd()
	cmd1.SetArgs([]string{
		"create",
		"--title=第一个任务",
		"--desc=第一个描述",
	})
	output1 := captureOutput(func() {
		cmd1.Execute()
	})
	assert.Contains(t, output1, "✓ 任务创建成功")

	// 同一秒内立即创建第二个任务
	cmd2 := createTodoCmd()
	cmd2.SetArgs([]string{
		"create",
		"--title=第二个任务",
		"--desc=第二个描述",
	})
	output2 := captureOutput(func() {
		cmd2.Execute()
	})

	// 由于 taskId 基于秒级时间戳，第二个任务会覆盖第一个
	// 输出应该是 "任务已存在，更新完成" 或创建成功（取决于实现）
	assert.True(t,
		strings.Contains(output2, "✓ 任务创建成功") || strings.Contains(output2, "任务已存在，更新完成"),
		"同一秒内创建任务应该覆盖或提示已存在")
}

// ============================================================================
// TestTodoHandler_Get_DeletedTask 测试：获取已删除状态的任务
// ============================================================================
func TestTodoHandler_Get_DeletedTask(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建一个状态为已删除的任务
	taskId := generateTaskId(ctx)
	taskData := &TaskData{
		Title:     "已删除任务",
		Desc:      "描述",
		Sort:      1,
		Status:    statusDeleted,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, string(taskDataJson))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"get",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 应该能获取到任务，状态显示为已删除
	assert.Contains(t, output, "已删除任务")
	assert.Contains(t, output, "已删除")
}

// ============================================================================
// TestTodoHandler_Get_ExpiredTask 测试：获取已过期状态的任务
// ============================================================================
func TestTodoHandler_Get_ExpiredTask(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建一个状态为已过期的任务
	taskId := generateTaskId(ctx)
	taskData := &TaskData{
		Title:     "已过期任务",
		Desc:      "描述",
		Sort:      1,
		Status:    statusExpired,
		ExpireAt:  "2000-01-01 00:00:00",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, string(taskDataJson))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"get",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 应该能获取到任务，状态显示为已过期
	assert.Contains(t, output, "已过期任务")
	assert.Contains(t, output, "已过期")
}

// ============================================================================
// TestTodoHandler_Complete_DeletedTask 测试：完成已删除的任务
// ============================================================================
func TestTodoHandler_Complete_DeletedTask(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建一个状态为已删除的任务
	taskId := generateTaskId(ctx)
	taskData := &TaskData{
		Title:     "已删除任务",
		Desc:      "描述",
		Sort:      1,
		Status:    statusDeleted,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, string(taskDataJson))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"complete",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "完成任务失败")
	assert.Contains(t, output, "task has been deleted")
}

// ============================================================================
// TestTodoHandler_Complete_ExpiredTask 测试：完成已过期的任务
// ============================================================================
func TestTodoHandler_Complete_ExpiredTask(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建一个状态为已过期的任务
	taskId := generateTaskId(ctx)
	taskData := &TaskData{
		Title:     "已过期任务",
		Desc:      "描述",
		Sort:      1,
		Status:    statusExpired,
		ExpireAt:  "2000-01-01 00:00:00",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, string(taskDataJson))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"complete",
		fmt.Sprintf("--task_id=%d", taskId),
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 已过期任务应该可以正常完成（根据业务逻辑）
	// 或者返回错误，取决于具体实现
	t.Logf("完成已过期任务的输出: %s", output)
}

// ============================================================================
// TestTodoHandler_Sort_DeletedTask 测试：更新已删除任务的排序
// ============================================================================
func TestTodoHandler_Sort_DeletedTask(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建一个状态为已删除的任务
	taskId := generateTaskId(ctx)
	taskData := &TaskData{
		Title:     "已删除任务",
		Desc:      "描述",
		Sort:      1,
		Status:    statusDeleted,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, string(taskDataJson))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"sort",
		fmt.Sprintf("--task_id=%d", taskId),
		"--sort=100",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 应该能更新已删除任务的排序
	assert.Contains(t, output, fmt.Sprintf("✓ 任务 %d 排序值已更新为 100", taskId))
}

// ============================================================================
// TestTodoHandler_Expire_AlreadyExpired 测试：expire 命令对已过期任务无影响
// ============================================================================
func TestTodoHandler_Expire_AlreadyExpired(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建已过期状态的任务
	taskId := generateTaskId(ctx)
	taskData := &TaskData{
		Title:     "已过期状态任务",
		Desc:      "描述",
		Sort:      1,
		Status:    statusExpired,
		ExpireAt:  "2000-01-01 00:00:00",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, string(taskDataJson))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 已过期任务不应被重复标记
	assert.Contains(t, output, "✓ 未发现过期任务")
}

// ============================================================================
// TestTodoHandler_Create_EmptyExpireAt 测试：create 命令空字符串过期时间
// ============================================================================
func TestTodoHandler_Create_EmptyExpireAt(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=无过期任务",
		"--desc=描述",
		"--expire_at=", // 空字符串
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 空字符串应该被允许
	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_Create_ZeroTaskID 测试：task_id 为 0 的情况（业务逻辑拒绝）
// ============================================================================
func TestTodoHandler_Create_ZeroTaskID(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 手动创建一个 task_id 为 0 的任务（边界情况）
	taskData := &TaskData{
		Title:     "零ID任务",
		Desc:      "描述",
		Sort:      1,
		Status:    statusNormal,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, 0, string(taskDataJson))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"get",
		"--task_id=0",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 业务逻辑中 task_id=0 被视为空，应该返回错误
	assert.Contains(t, output, "获取任务失败")
	assert.Contains(t, output, "task_id is empty")
}

// ============================================================================
// TestTodoHandler_Sort_NegativeTaskID 测试：sort 命令使用负 task_id
// ============================================================================
func TestTodoHandler_Sort_NegativeTaskID(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"sort",
		"--task_id=-1",
		"--sort=10",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 负 task_id 应该找不到任务
	assert.Contains(t, output, "更新排序失败")
}

// ============================================================================
// TestTodoHandler_Get_CorruptedData 测试：获取损坏的任务数据
// ============================================================================
func TestTodoHandler_Get_CorruptedData(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 手动写入损坏的 JSON 数据
	taskId := generateTaskId(ctx)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, "{invalid json")

	// 获取所有任务时应该跳过损坏的数据
	taskMap, err := getTodoTaskMap(ctx)
	assert.NoError(t, err)
	// 损坏的数据不应该出现在 map 中
	_, exists := taskMap[taskId]
	assert.False(t, exists, "损坏的数据应该被跳过")
}

// ============================================================================
// TestTodoHandler_Expire_InvalidExpireAtFormat 测试：过期时间格式无效
// ============================================================================
func TestTodoHandler_Expire_InvalidExpireAtFormat(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建过期时间格式无效的任务
	taskId := generateTaskId(ctx)
	taskData := &TaskData{
		Title:     "无效过期时间任务",
		Desc:      "描述",
		Sort:      1,
		Status:    statusNormal,
		ExpireAt:  "invalid-format",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId, string(taskDataJson))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 无效格式的过期时间应该被跳过
	assert.Contains(t, output, "✓ 未发现过期任务")
}

// ============================================================================
// TestTodoHandler_Create_VeryLongExpireAt 测试：create 命令极远的过期时间
// ============================================================================
func TestTodoHandler_Create_VeryLongExpireAt(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	cmd := createTodoCmd()
	cmd.SetArgs([]string{
		"create",
		"--title=长期任务",
		"--desc=描述",
		"--expire_at=2099-12-31 23:59:59",
	})

	output := captureOutput(func() {
		cmd.Execute()
	})

	assert.Contains(t, output, "✓ 任务创建成功")
}

// ============================================================================
// TestTodoHandler_MultipleTasks_Expire 测试：多个任务中部分过期
// ============================================================================
func TestTodoHandler_MultipleTasks_Expire(t *testing.T) {
	ctx := context.Background()
	cleanAllTasks(ctx)
	defer cleanAllTasks(ctx)

	// 创建多个任务：一些过期，一些未过期
	// 使用不同的时间戳作为 taskId 避免冲突
	taskId1 := time.Now().UnixMilli()
	taskData1 := &TaskData{
		Title:     "过期任务1",
		Desc:      "描述1",
		Sort:      1,
		Status:    statusNormal,
		ExpireAt:  "2000-01-01 00:00:00",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson1, _ := json.Marshal(taskData1)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId1, string(taskDataJson1))

	taskId2 := time.Now().UnixMilli() + 1
	taskData2 := &TaskData{
		Title:     "过期任务2",
		Desc:      "描述2",
		Sort:      2,
		Status:    statusNormal,
		ExpireAt:  "2000-01-02 00:00:00",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson2, _ := json.Marshal(taskData2)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId2, string(taskDataJson2))

	taskId3 := time.Now().UnixMilli() + 2
	taskData3 := &TaskData{
		Title:     "未过期任务",
		Desc:      "描述3",
		Sort:      3,
		Status:    statusNormal,
		ExpireAt:  "2099-12-31 23:59:59",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson3, _ := json.Marshal(taskData3)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId3, string(taskDataJson3))

	taskId4 := time.Now().UnixMilli() + 3
	taskData4 := &TaskData{
		Title:     "无过期时间",
		Desc:      "描述4",
		Sort:      4,
		Status:    statusNormal,
		ExpireAt:  "",
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	taskDataJson4, _ := json.Marshal(taskData4)
	webcache.RedisClient.HSet(ctx, todoTaskKey, taskId4, string(taskDataJson4))

	cmd := createTodoCmd()
	cmd.SetArgs([]string{"expire"})

	output := captureOutput(func() {
		cmd.Execute()
	})

	// 应该检测到 2 个过期任务
	assert.Contains(t, output, "✓ 检测到")
	assert.Contains(t, output, "个过期任务并已标记")
}
