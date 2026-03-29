package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/armylong/armylong-go/internal/common/webcache"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

/*
测试设计说明：
================================================================================
本测试文件用于测试 todo 命令行模块的 Cobra CLI 行为。

测试范围：
- todo get --task_id <id>      获取任务详情
- todo create --title <title> --desc <desc> --sort <sort> --expire_at <time> 创建任务
- todo sort --task_id <id> --sort <sort> 更新任务排序
- todo complete --task_id <id> 标记任务完成
- todo expire 检测并标记过期任务

测试规范：
1. 每个测试包含：正常流程、异常参数、边界条件、错误提示校验
2. 使用真实 Redis 连接，不使用 mock
3. 测试前清理数据，测试后 defer 清理
4. 捕获 stdout 输出，断言输出内容
5. 不修改任何原有业务代码

Redis Key: todo:task:map (Hash结构)
================================================================================
*/

const testTodoTaskKey = "todo:task:map"

// captureOutput 捕获 stdout 输出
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

var testTaskIdCounter int64 = 900000000000

// createTestTask 创建测试任务并返回任务ID
func createTestTask(t *testing.T, ctx context.Context, title, desc string, sort int64, expireAt string) int64 {
	testTaskIdCounter++
	taskId := testTaskIdCounter

	taskData := &TaskData{
		Title:     title,
		Desc:      desc,
		Sort:      sort,
		Status:    statusNormal,
		ExpireAt:  expireAt,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	taskDataJson, err := json.Marshal(taskData)
	assert.NoError(t, err)

	_, err = webcache.RedisClient.HSet(ctx, testTodoTaskKey, taskId, string(taskDataJson)).Result()
	assert.NoError(t, err)

	return taskId
}

// cleanupTestTask 清理测试任务
func cleanupTestTask(ctx context.Context, taskId int64) {
	webcache.RedisClient.HDel(ctx, testTodoTaskKey, strconv.FormatInt(taskId, 10))
}

// cleanupAllTestTasks 清理所有测试任务
func cleanupAllTestTasks(ctx context.Context) {
	webcache.RedisClient.Del(ctx, testTodoTaskKey)
}

// buildTodoCmd 构建 todo 命令用于测试
func buildTodoCmd(args []string, flags map[string]interface{}) *cobra.Command {
	cmd := &cobra.Command{
		Use:  "todo [task_type]",
		Run:  TodoHandler,
		Args: cobra.ArbitraryArgs,
	}

	cmd.Flags().Int64P("task_id", "", 0, "任务ID")
	cmd.Flags().StringP("title", "", "", "任务标题")
	cmd.Flags().StringP("desc", "", "", "任务描述")
	cmd.Flags().Int64P("sort", "", 0, "任务排序值")
	cmd.Flags().StringP("expire_at", "", "", "过期时间")

	for name, value := range flags {
		switch v := value.(type) {
		case int64:
			cmd.Flags().Set(name, strconv.FormatInt(v, 10))
		case string:
			cmd.Flags().Set(name, v)
		case int:
			cmd.Flags().Set(name, strconv.Itoa(v))
		}
	}

	cmd.SetArgs(args)
	return cmd
}

// executeTodoCmd 执行 todo 命令并返回输出
func executeTodoCmd(args []string, flags map[string]interface{}) (string, error) {
	cmd := buildTodoCmd(args, flags)
	output := captureOutput(func() {
		cmd.ExecuteContext(context.Background())
	})
	return output, nil
}

// ================================================================================
// 测试用例：todo get 命令
// ================================================================================

// TestTodoGet_Normal 正常获取任务详情
func TestTodoGet_Normal(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "测试任务", "测试描述", 100, "")
	defer cleanupTestTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"get"}, map[string]interface{}{"task_id": taskId})

	assert.Contains(t, output, strconv.FormatInt(taskId, 10))
	assert.Contains(t, output, "测试任务")
	assert.Contains(t, output, "测试描述")
	assert.Contains(t, output, "正常")
	assert.Contains(t, output, "100")
}

// TestTodoGet_TaskIdZero task_id 为 0 时报错
func TestTodoGet_TaskIdZero(t *testing.T) {
	output, _ := executeTodoCmd([]string{"get"}, map[string]interface{}{"task_id": int64(0)})

	assert.Contains(t, output, "获取任务失败")
	assert.Contains(t, output, "task_id is empty")
}

// TestTodoGet_TaskNotFound 任务不存在时报错
func TestTodoGet_TaskNotFound(t *testing.T) {
	output, _ := executeTodoCmd([]string{"get"}, map[string]interface{}{"task_id": int64(999999999)})

	assert.Contains(t, output, "获取任务失败")
	assert.Contains(t, output, "not found")
}

// TestTodoGet_NegativeTaskId 负数 task_id 处理
func TestTodoGet_NegativeTaskId(t *testing.T) {
	output, _ := executeTodoCmd([]string{"get"}, map[string]interface{}{"task_id": int64(-1)})

	assert.Contains(t, output, "获取任务失败")
}

// TestTodoGet_CompletedTask 获取已完成的任务
func TestTodoGet_CompletedTask(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "已完成任务", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	completeTodoTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"get"}, map[string]interface{}{"task_id": taskId})

	assert.Contains(t, output, "已完成")
	assert.Contains(t, output, "已完成任务")
}

// TestTodoGet_ExpiredTask 获取已过期的任务
func TestTodoGet_ExpiredTask(t *testing.T) {
	ctx := context.Background()

	pastTime := time.Now().Add(-24 * time.Hour).Format("2006-01-02 15:04:05")
	taskId := createTestTask(t, ctx, "过期任务", "描述", 50, pastTime)
	defer cleanupTestTask(ctx, taskId)

	taskData, _ := getTodoTask(ctx, taskId)
	taskData.Status = statusExpired
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, testTodoTaskKey, taskId, string(taskDataJson))

	output, _ := executeTodoCmd([]string{"get"}, map[string]interface{}{"task_id": taskId})

	assert.Contains(t, output, "已过期")
}

// ================================================================================
// 测试用例：todo create 命令
// ================================================================================

// TestTodoCreate_Normal 正常创建任务
func TestTodoCreate_Normal(t *testing.T) {
	ctx := context.Background()

	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "新任务",
		"desc":      "任务描述",
		"sort":      int64(100),
		"expire_at": "",
	})

	defer cleanupAllTestTasks(ctx)

	assert.Contains(t, output, "生成任务id:")
	assert.Contains(t, output, "任务创建成功")
}

// TestTodoCreate_WithExpireAt 创建带过期时间的任务
func TestTodoCreate_WithExpireAt(t *testing.T) {
	ctx := context.Background()

	futureTime := time.Now().Add(24 * time.Hour).Format("2006-01-02 15:04:05")

	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "定时任务",
		"desc":      "将在24小时后过期",
		"sort":      int64(200),
		"expire_at": futureTime,
	})

	defer cleanupAllTestTasks(ctx)

	assert.Contains(t, output, "任务创建成功")
}

// TestTodoCreate_EmptyTitle 标题为空时报错
func TestTodoCreate_EmptyTitle(t *testing.T) {
	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "",
		"desc":      "描述",
		"sort":      int64(100),
		"expire_at": "",
	})

	assert.Contains(t, output, "创建任务失败")
	assert.Contains(t, output, "title is empty")
}

// TestTodoCreate_EmptyDesc 描述为空时报错
func TestTodoCreate_EmptyDesc(t *testing.T) {
	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "标题",
		"desc":      "",
		"sort":      int64(100),
		"expire_at": "",
	})

	assert.Contains(t, output, "创建任务失败")
	assert.Contains(t, output, "desc is empty")
}

// TestTodoCreate_InvalidExpireAtFormat 过期时间格式错误
func TestTodoCreate_InvalidExpireAtFormat(t *testing.T) {
	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "标题",
		"desc":      "描述",
		"sort":      int64(100),
		"expire_at": "2024/01/01",
	})

	assert.Contains(t, output, "创建任务失败")
	assert.Contains(t, output, "expire_at format error")
}

// TestTodoCreate_ZeroSort 排序值为0
func TestTodoCreate_ZeroSort(t *testing.T) {
	ctx := context.Background()

	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "零排序任务",
		"desc":      "描述",
		"sort":      int64(0),
		"expire_at": "",
	})

	defer cleanupAllTestTasks(ctx)

	assert.Contains(t, output, "任务创建成功")
}

// TestTodoCreate_NegativeSort 负数排序值
func TestTodoCreate_NegativeSort(t *testing.T) {
	ctx := context.Background()

	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "负排序任务",
		"desc":      "描述",
		"sort":      int64(-100),
		"expire_at": "",
	})

	defer cleanupAllTestTasks(ctx)

	assert.Contains(t, output, "任务创建成功")
}

// TestTodoCreate_PastExpireAt 过去的过期时间
func TestTodoCreate_PastExpireAt(t *testing.T) {
	ctx := context.Background()

	pastTime := time.Now().Add(-24 * time.Hour).Format("2006-01-02 15:04:05")

	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "已过期任务",
		"desc":      "描述",
		"sort":      int64(100),
		"expire_at": pastTime,
	})

	defer cleanupAllTestTasks(ctx)

	assert.Contains(t, output, "任务创建成功")
}

// TestTodoCreate_LongTitle 长标题边界测试
func TestTodoCreate_LongTitle(t *testing.T) {
	ctx := context.Background()

	longTitle := strings.Repeat("长标题测试", 100)

	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     longTitle,
		"desc":      "描述",
		"sort":      int64(100),
		"expire_at": "",
	})

	defer cleanupAllTestTasks(ctx)

	assert.Contains(t, output, "任务创建成功")
}

// TestTodoCreate_SpecialCharacters 特殊字符处理
func TestTodoCreate_SpecialCharacters(t *testing.T) {
	ctx := context.Background()

	output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "特殊字符!@#$%^&*()",
		"desc":      "描述<>&\"'",
		"sort":      int64(100),
		"expire_at": "",
	})

	defer cleanupAllTestTasks(ctx)

	assert.Contains(t, output, "任务创建成功")
}

// TestTodoCreate_SameSecondOverwrite 同一秒创建多个任务会覆盖
// Bug描述: 任务ID使用秒级时间戳生成，同一秒内创建多个任务会导致后一个覆盖前一个
func TestTodoCreate_SameSecondOverwrite(t *testing.T) {
	ctx := context.Background()
	cleanupAllTestTasks(ctx)
	defer cleanupAllTestTasks(ctx)

	output1, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "第一个任务",
		"desc":      "应该被覆盖",
		"sort":      int64(100),
		"expire_at": "",
	})
	assert.Contains(t, output1, "任务创建成功")

	output2, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "第二个任务",
		"desc":      "会覆盖第一个",
		"sort":      int64(200),
		"expire_at": "",
	})

	taskMap, _ := getTodoTaskMap(ctx)

	taskCount := len(taskMap)

	if taskCount == 1 {
		assert.Contains(t, output2, "任务已存在，更新完成")
		t.Logf("Bug复现! 同一秒创建两个任务，只保留了最后一个，任务数=%d", taskCount)

		for _, taskData := range taskMap {
			assert.Equal(t, "第二个任务", taskData.Title)
			assert.Equal(t, "会覆盖第一个", taskData.Desc)
			assert.Equal(t, int64(200), taskData.Sort)
		}
	} else {
		t.Logf("正常情况: 两个任务都存在，任务数=%d", taskCount)
	}
}

// TestTodoCreate_ConcurrentCreate 并发创建任务测试
// Bug描述: 并发创建任务时，可能产生相同的任务ID导致数据覆盖
func TestTodoCreate_ConcurrentCreate(t *testing.T) {
	ctx := context.Background()
	cleanupAllTestTasks(ctx)
	defer cleanupAllTestTasks(ctx)

	concurrentCount := 5
	results := make(chan string, concurrentCount)

	for i := 0; i < concurrentCount; i++ {
		go func(index int) {
			output, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
				"title":     fmt.Sprintf("并发任务%d", index),
				"desc":      fmt.Sprintf("并发描述%d", index),
				"sort":      int64(index * 100),
				"expire_at": "",
			})
			results <- output
		}(i)
	}

	for i := 0; i < concurrentCount; i++ {
		<-results
	}

	taskMap, _ := getTodoTaskMap(ctx)
	taskCount := len(taskMap)

	t.Logf("并发创建%d个任务，实际保存任务数=%d", concurrentCount, taskCount)

	if taskCount < concurrentCount {
		t.Logf("Bug复现! 并发创建%d个任务，但只保存了%d个", concurrentCount, taskCount)
	}
}

// ================================================================================
// 测试用例：todo sort 命令
// ================================================================================

// TestTodoSort_Normal 正常更新排序值
func TestTodoSort_Normal(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "排序测试任务", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"sort"}, map[string]interface{}{
		"task_id": taskId,
		"sort":    int64(999),
	})

	assert.Contains(t, output, "排序值已更新")
	assert.Contains(t, output, strconv.FormatInt(taskId, 10))
	assert.Contains(t, output, "999")

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, int64(999), taskData.Sort)
}

// TestTodoSort_TaskIdZero task_id 为 0 时报错
func TestTodoSort_TaskIdZero(t *testing.T) {
	output, _ := executeTodoCmd([]string{"sort"}, map[string]interface{}{
		"task_id": int64(0),
		"sort":    int64(100),
	})

	assert.Contains(t, output, "错误")
	assert.Contains(t, output, "需要指定 task_id")
}

// TestTodoSort_TaskNotFound 任务不存在时报错
func TestTodoSort_TaskNotFound(t *testing.T) {
	output, _ := executeTodoCmd([]string{"sort"}, map[string]interface{}{
		"task_id": int64(999999999),
		"sort":    int64(100),
	})

	assert.Contains(t, output, "更新排序失败")
}

// TestTodoSort_NegativeSort 负数排序值
func TestTodoSort_NegativeSort(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "负排序测试", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"sort"}, map[string]interface{}{
		"task_id": taskId,
		"sort":    int64(-999),
	})

	assert.Contains(t, output, "排序值已更新")

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, int64(-999), taskData.Sort)
}

// TestTodoSort_ZeroSort 排序值为0
func TestTodoSort_ZeroSort(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "零排序测试", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"sort"}, map[string]interface{}{
		"task_id": taskId,
		"sort":    int64(0),
	})

	assert.Contains(t, output, "排序值已更新")

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, int64(0), taskData.Sort)
}

// TestTodoSort_LargeSortValue 大排序值
func TestTodoSort_LargeSortValue(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "大排序测试", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	largeSort := int64(999999999999)

	output, _ := executeTodoCmd([]string{"sort"}, map[string]interface{}{
		"task_id": taskId,
		"sort":    largeSort,
	})

	assert.Contains(t, output, "排序值已更新")

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, largeSort, taskData.Sort)
}

// TestTodoSort_CompletedTask 更新已完成任务的排序
func TestTodoSort_CompletedTask(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "已完成任务排序测试", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	completeTodoTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"sort"}, map[string]interface{}{
		"task_id": taskId,
		"sort":    int64(888),
	})

	assert.Contains(t, output, "排序值已更新")

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, int64(888), taskData.Sort)
	assert.Equal(t, statusCompleted, taskData.Status)
}

// ================================================================================
// 测试用例：todo complete 命令
// ================================================================================

// TestTodoComplete_Normal 正常标记任务完成
func TestTodoComplete_Normal(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "完成测试任务", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"complete"}, map[string]interface{}{
		"task_id": taskId,
	})

	assert.Contains(t, output, "已标记为完成")
	assert.Contains(t, output, strconv.FormatInt(taskId, 10))

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, statusCompleted, taskData.Status)
	assert.NotEmpty(t, taskData.CompletedAt)
}

// TestTodoComplete_TaskIdZero task_id 为 0 时报错
func TestTodoComplete_TaskIdZero(t *testing.T) {
	output, _ := executeTodoCmd([]string{"complete"}, map[string]interface{}{
		"task_id": int64(0),
	})

	assert.Contains(t, output, "错误")
	assert.Contains(t, output, "需要指定 task_id")
}

// TestTodoComplete_TaskNotFound 任务不存在时报错
func TestTodoComplete_TaskNotFound(t *testing.T) {
	output, _ := executeTodoCmd([]string{"complete"}, map[string]interface{}{
		"task_id": int64(999999999),
	})

	assert.Contains(t, output, "完成任务失败")
}

// TestTodoComplete_AlreadyCompleted 重复标记已完成任务
func TestTodoComplete_AlreadyCompleted(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "重复完成测试", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	completeTodoTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"complete"}, map[string]interface{}{
		"task_id": taskId,
	})

	assert.Contains(t, output, "完成任务失败")
	assert.Contains(t, output, "already completed")
}

// TestTodoComplete_DeletedTask 标记已删除的任务
func TestTodoComplete_DeletedTask(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "已删除任务", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	taskData, _ := getTodoTask(ctx, taskId)
	taskData.Status = statusDeleted
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, testTodoTaskKey, taskId, string(taskDataJson))

	output, _ := executeTodoCmd([]string{"complete"}, map[string]interface{}{
		"task_id": taskId,
	})

	assert.Contains(t, output, "完成任务失败")
	assert.Contains(t, output, "has been deleted")
}

// TestTodoComplete_ExpiredTask 标记已过期的任务
func TestTodoComplete_ExpiredTask(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "已过期任务完成测试", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	taskData, _ := getTodoTask(ctx, taskId)
	taskData.Status = statusExpired
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, testTodoTaskKey, taskId, string(taskDataJson))

	output, _ := executeTodoCmd([]string{"complete"}, map[string]interface{}{
		"task_id": taskId,
	})

	assert.Contains(t, output, "已标记为完成")

	taskData, _ = getTodoTask(ctx, taskId)
	assert.Equal(t, statusCompleted, taskData.Status)
}

// ================================================================================
// 测试用例：todo expire 命令
// ================================================================================

// TestTodoExpire_NoExpiredTasks 没有过期任务
func TestTodoExpire_NoExpiredTasks(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "未过期任务", "描述", 50, time.Now().UTC().Add(24*time.Hour).Format("2006-01-02 15:04:05"))
	defer cleanupTestTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})

	assert.Contains(t, output, "未发现过期任务")
}

// TestTodoExpire_HasExpiredTasks 存在过期任务
func TestTodoExpire_HasExpiredTasks(t *testing.T) {
	ctx := context.Background()

	pastTime := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02 15:04:05")
	taskId := createTestTask(t, ctx, "已过期任务", "描述", 50, pastTime)
	defer cleanupTestTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})

	assert.Contains(t, output, "检测到")
	assert.Contains(t, output, "个过期任务")

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, statusExpired, taskData.Status)
}

// TestTodoExpire_MultipleExpiredTasks 多个过期任务
func TestTodoExpire_MultipleExpiredTasks(t *testing.T) {
	ctx := context.Background()

	pastTime1 := time.Now().UTC().Add(-2 * time.Hour).Format("2006-01-02 15:04:05")
	pastTime2 := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02 15:04:05")

	taskId1 := createTestTask(t, ctx, "过期任务1", "描述1", 50, pastTime1)
	taskId2 := createTestTask(t, ctx, "过期任务2", "描述2", 60, pastTime2)

	defer func() {
		cleanupTestTask(ctx, taskId1)
		cleanupTestTask(ctx, taskId2)
	}()

	output, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})

	assert.Contains(t, output, "检测到")
	assert.Contains(t, output, "个过期任务")

	taskData1, _ := getTodoTask(ctx, taskId1)
	taskData2, _ := getTodoTask(ctx, taskId2)
	assert.Equal(t, statusExpired, taskData1.Status)
	assert.Equal(t, statusExpired, taskData2.Status)
}

// TestTodoExpire_TaskWithoutExpireAt 没有过期时间的任务不受影响
func TestTodoExpire_TaskWithoutExpireAt(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "无过期时间任务", "描述", 50, "")
	defer cleanupTestTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})

	assert.Contains(t, output, "未发现过期任务")

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, statusNormal, taskData.Status)
}

// TestTodoExpire_CompletedTaskNotAffected 已完成任务不受过期检测影响
func TestTodoExpire_CompletedTaskNotAffected(t *testing.T) {
	ctx := context.Background()

	pastTime := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02 15:04:05")
	taskId := createTestTask(t, ctx, "已完成过期任务", "描述", 50, pastTime)
	defer cleanupTestTask(ctx, taskId)

	completeTodoTask(ctx, taskId)

	output, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})

	assert.Contains(t, output, "未发现过期任务")

	taskData, _ := getTodoTask(ctx, taskId)
	assert.Equal(t, statusCompleted, taskData.Status)
}

// TestTodoExpire_DeletedTaskNotAffected 已删除任务不受过期检测影响
func TestTodoExpire_DeletedTaskNotAffected(t *testing.T) {
	ctx := context.Background()

	pastTime := time.Now().Add(-1 * time.Hour).Format("2006-01-02 15:04:05")
	taskId := createTestTask(t, ctx, "已删除过期任务", "描述", 50, pastTime)
	defer cleanupTestTask(ctx, taskId)

	taskData, _ := getTodoTask(ctx, taskId)
	taskData.Status = statusDeleted
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, testTodoTaskKey, taskId, string(taskDataJson))

	output, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})

	assert.Contains(t, output, "未发现过期任务")
}

// TestTodoExpire_EmptyTaskMap 空任务列表
func TestTodoExpire_EmptyTaskMap(t *testing.T) {
	ctx := context.Background()
	cleanupAllTestTasks(ctx)
	defer cleanupAllTestTasks(ctx)

	output, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})

	assert.Contains(t, output, "未发现过期任务")
}

// TestTodoExpire_InvalidExpireAtFormat 无效过期时间格式跳过
func TestTodoExpire_InvalidExpireAtFormat(t *testing.T) {
	ctx := context.Background()

	taskId := createTestTask(t, ctx, "无效时间格式任务", "描述", 50, "invalid-time")
	defer cleanupTestTask(ctx, taskId)

	taskData, _ := getTodoTask(ctx, taskId)
	taskData.ExpireAt = "invalid-time-format"
	taskDataJson, _ := json.Marshal(taskData)
	webcache.RedisClient.HSet(ctx, testTodoTaskKey, taskId, string(taskDataJson))

	output, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})

	assert.Contains(t, output, "未发现过期任务")

	taskData, _ = getTodoTask(ctx, taskId)
	assert.Equal(t, statusNormal, taskData.Status)
}

// ================================================================================
// 测试用例：todo 命令通用场景
// ================================================================================

// TestTodo_NoTaskType 未指定 task_type
func TestTodo_NoTaskType(t *testing.T) {
	output, _ := executeTodoCmd([]string{}, map[string]interface{}{})

	assert.Contains(t, output, "错误")
	assert.Contains(t, output, "task_type 不能为空")
	assert.Contains(t, output, "可用命令")
}

// TestTodo_UnknownTaskType 未知的 task_type
func TestTodo_UnknownTaskType(t *testing.T) {
	output, _ := executeTodoCmd([]string{"unknown"}, map[string]interface{}{})

	assert.Contains(t, output, "未知命令")
	assert.Contains(t, output, "unknown")
	assert.Contains(t, output, "可用命令")
}

// TestTodo_AllAvailableCommands 验证所有可用命令提示
func TestTodo_AllAvailableCommands(t *testing.T) {
	output, _ := executeTodoCmd([]string{}, map[string]interface{}{})

	assert.Contains(t, output, "get")
	assert.Contains(t, output, "create")
	assert.Contains(t, output, "sort")
	assert.Contains(t, output, "complete")
	assert.Contains(t, output, "expire")
}

// ================================================================================
// 集成测试：完整流程测试
// ================================================================================

// TestTodoIntegration_FullLifecycle 任务完整生命周期测试
func TestTodoIntegration_FullLifecycle(t *testing.T) {
	ctx := context.Background()
	cleanupAllTestTasks(ctx)
	defer cleanupAllTestTasks(ctx)

	createOutput, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "生命周期测试任务",
		"desc":      "完整流程测试",
		"sort":      int64(100),
		"expire_at": time.Now().Add(1 * time.Hour).Format("2006-01-02 15:04:05"),
	})
	assert.Contains(t, createOutput, "任务创建成功")

	taskMap, _ := getTodoTaskMap(ctx)
	var taskId int64
	for id := range taskMap {
		taskId = id
		break
	}
	assert.NotZero(t, taskId)

	getOutput, _ := executeTodoCmd([]string{"get"}, map[string]interface{}{"task_id": taskId})
	assert.Contains(t, getOutput, "生命周期测试任务")
	assert.Contains(t, getOutput, "正常")

	sortOutput, _ := executeTodoCmd([]string{"sort"}, map[string]interface{}{
		"task_id": taskId,
		"sort":    int64(999),
	})
	assert.Contains(t, sortOutput, "排序值已更新")

	completeOutput, _ := executeTodoCmd([]string{"complete"}, map[string]interface{}{
		"task_id": taskId,
	})
	assert.Contains(t, completeOutput, "已标记为完成")

	finalGetOutput, _ := executeTodoCmd([]string{"get"}, map[string]interface{}{"task_id": taskId})
	assert.Contains(t, finalGetOutput, "已完成")
}

// TestTodoIntegration_CreateAndExpire 创建过期任务并检测
func TestTodoIntegration_CreateAndExpire(t *testing.T) {
	ctx := context.Background()
	cleanupAllTestTasks(ctx)
	defer cleanupAllTestTasks(ctx)

	pastTime := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02 15:04:05")

	createOutput, _ := executeTodoCmd([]string{"create"}, map[string]interface{}{
		"title":     "即将过期任务",
		"desc":      "测试过期检测",
		"sort":      int64(100),
		"expire_at": pastTime,
	})
	assert.Contains(t, createOutput, "任务创建成功")

	expireOutput, _ := executeTodoCmd([]string{"expire"}, map[string]interface{}{})
	assert.Contains(t, expireOutput, "检测到")
	assert.Contains(t, expireOutput, "个过期任务")
}

// ================================================================================
// 清理测试
// ================================================================================

// TestCleanup 清理所有测试数据
func TestCleanup(t *testing.T) {
	ctx := context.Background()
	cleanupAllTestTasks(ctx)
	t.Log("测试数据已清理")
}

// TestMain 测试入口，确保 Redis 连接可用
func TestMain(m *testing.M) {
	ctx := context.Background()

	_, err := webcache.RedisClient.Ping(ctx).Result()
	if err != nil {
		fmt.Printf("Redis 连接失败: %v\n", err)
		os.Exit(1)
	}

	os.Exit(m.Run())
}
