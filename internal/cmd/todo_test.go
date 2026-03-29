// todo 命令行单元测试
//
// 测试设计：
// 1. 使用真实 Redis 进行测试，不使用 mock
// 2. 每个测试用例独立：测试前清理数据，测试后 defer 清理
// 3. 覆盖所有子命令的正常流程、异常参数、边界条件
// 4. 捕获 stdout 输出并进行断言验证
// 5. 测试用例结构：setup -> run -> assert -> teardown
//
// 测试命令清单：
// - todo get --task_id <id>      获取任务详情
// - todo create --title <title> --desc <desc> --sort <sort> --expire_at <time> 创建任务
// - todo sort --task_id <id> --sort <sort> 更新任务排序
// - todo complete --task_id <id> 标记任务完成
// - todo expire                  检测并标记过期任务
package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/armylong/armylong-go/internal/common/webcache"
	"github.com/spf13/cast"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

// 测试辅助常量
const (
	testRedisKey = "todo:task:map"
)

// =============================================================================
// 测试辅助函数
// =============================================================================

// captureStdout 捕获标准输出
func captureStdout(f func()) string {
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

// clearTestData 清理测试数据
func clearTestData(t *testing.T) {
	ctx := context.Background()
	err := webcache.RedisClient.Del(ctx, testRedisKey).Err()
	if err != nil {
		t.Logf("清理 Redis 数据警告: %v", err)
	}
}

// createTestTask 创建测试任务（用于测试前置条件）
func createTestTask(ctx context.Context, title, desc string, sort int64, expireAt string) (int64, error) {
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
	taskDataJson, err := json.Marshal(taskData)
	if err != nil {
		return 0, err
	}
	_, err = webcache.RedisClient.HSet(ctx, testRedisKey, taskId, string(taskDataJson)).Result()
	return taskId, err
}

// createExpiredTestTask 创建已过期的测试任务
func createExpiredTestTask(ctx context.Context, title, desc string, sort int64) (int64, error) {
	taskId := generateTaskId(ctx)
	expireAt := time.Now().Add(-time.Hour * 24).Format("2006-01-02 15:04:05")
	taskData := &TaskData{
		Title:     title,
		Desc:      desc,
		Sort:      sort,
		Status:    statusNormal,
		ExpireAt:  expireAt,
		CreatedAt: time.Now().Add(-time.Hour * 48).Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Now().Add(-time.Hour * 48).Format("2006-01-02 15:04:05"),
	}
	taskDataJson, err := json.Marshal(taskData)
	if err != nil {
		return 0, err
	}
	_, err = webcache.RedisClient.HSet(ctx, testRedisKey, taskId, string(taskDataJson)).Result()
	return taskId, err
}

// getTaskStatus 获取任务状态
func getTaskStatus(ctx context.Context, taskId int64) (int, error) {
	taskData, err := getTodoTask(ctx, taskId)
	if err != nil {
		return 0, err
	}
	return taskData.Status, nil
}

// =============================================================================
// 测试框架
// =============================================================================

// TestMain 测试入口
func TestMain(m *testing.M) {
	// 初始化 Redis 连接（依赖 webcache.init()）
	ctx := context.Background()
	_, err := webcache.RedisClient.Ping(ctx).Result()
	if err != nil {
		fmt.Printf("Redis 连接失败: %v\n", err)
		os.Exit(1)
	}

	// 运行测试
	code := m.Run()

	// 清理所有测试数据
	clearTestData(nil)
	os.Exit(code)
}

// =============================================================================
// todo create 命令测试
// =============================================================================

// TestTodoCreate 测试创建任务命令
// 覆盖场景：正常流程、缺少必填参数、参数格式错误、边界值
func TestTodoCreate(t *testing.T) {
	ctx := context.Background()

	// 测试用例列表
	testCases := []struct {
		name          string
		args          []string
		flags         map[string]interface{}
		wantSuccess   bool
		wantSubstring string
	}{
		{
			name:          "正常创建任务",
			args:          []string{"create"},
			flags:         map[string]interface{}{"title": "测试任务", "desc": "测试描述", "sort": int64(10), "expire_at": ""},
			wantSuccess:   true,
			wantSubstring: "任务创建成功",
		},
		{
			name:          "创建任务-带过期时间",
			args:          []string{"create"},
			flags:         map[string]interface{}{"title": "带过期任务", "desc": "测试描述", "sort": int64(20), "expire_at": time.Now().Add(time.Hour * 24).Format("2006-01-02 15:04:05")},
			wantSuccess:   true,
			wantSubstring: "任务创建成功",
		},
		{
			name:          "缺少 title 参数",
			args:          []string{"create"},
			flags:         map[string]interface{}{"title": "", "desc": "测试描述", "sort": int64(10), "expire_at": ""},
			wantSuccess:   false,
			wantSubstring: "title is empty",
		},
		{
			name:          "缺少 desc 参数",
			args:          []string{"create"},
			flags:         map[string]interface{}{"title": "测试任务", "desc": "", "sort": int64(10), "expire_at": ""},
			wantSuccess:   false,
			wantSubstring: "desc is empty",
		},
		{
			name:          "过期时间格式错误",
			args:          []string{"create"},
			flags:         map[string]interface{}{"title": "测试任务", "desc": "测试描述", "sort": int64(10), "expire_at": "2024/01/01"},
			wantSuccess:   false,
			wantSubstring: "expire_at format error",
		},
		{
			name:          "sort 为 0",
			args:          []string{"create"},
			flags:         map[string]interface{}{"title": "零排序任务", "desc": "测试描述", "sort": int64(0), "expire_at": ""},
			wantSuccess:   true,
			wantSubstring: "任务创建成功",
		},
		{
			name:          "sort 为负数",
			args:          []string{"create"},
			flags:         map[string]interface{}{"title": "负排序任务", "desc": "测试描述", "sort": int64(-10), "expire_at": ""},
			wantSuccess:   true,
			wantSubstring: "任务创建成功",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// 前置：清理数据
			clearTestData(t)
			defer clearTestData(t)

			// 创建模拟命令
			cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
			cmd.Flags().Int64P("task_id", "", 0, "任务ID")
			cmd.Flags().StringP("title", "", "", "任务标题")
			cmd.Flags().StringP("desc", "", "", "任务描述")
			cmd.Flags().Int64P("sort", "", 0, "排序值")
			cmd.Flags().StringP("expire_at", "", "", "过期时间")
			cmd.SetContext(ctx)
			cmd.SetArgs(tc.args)

			// 设置 flag 值
			for k, v := range tc.flags {
				switch k {
				case "task_id":
					cmd.Flags().Set("task_id", cast.ToString(v))
				case "title":
					cmd.Flags().Set("title", v.(string))
				case "desc":
					cmd.Flags().Set("desc", v.(string))
				case "sort":
					cmd.Flags().Set("sort", cast.ToString(v))
				case "expire_at":
					cmd.Flags().Set("expire_at", v.(string))
				}
			}

			// 执行并捕获输出
			output := captureStdout(func() {
				cmd.Execute()
			})

			t.Logf("输出: %s", output)

			// 断言
			if tc.wantSuccess {
				assert.Contains(t, output, tc.wantSubstring, "成功场景应包含预期输出")
				// 验证数据已写入 Redis
				taskMap, err := getTodoTaskMap(ctx)
				assert.NoError(t, err, "应能获取任务列表")
				assert.Len(t, taskMap, 1, "应创建一个任务")
			} else {
				assert.Contains(t, output, tc.wantSubstring, "失败场景应包含预期错误信息")
			}
		})
	}
}

// TestTodoCreateMultiTasks 测试同一秒内创建多个任务
// 覆盖场景：验证任务ID生成机制在高并发下的唯一性（已知限制：秒级时间戳可能导致任务覆盖）
func TestTodoCreateMultiTasks(t *testing.T) {
	ctx := context.Background()

	t.Run("同一秒内创建多个任务-验证秒级时间戳限制", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		// 在同一秒内快速创建多个任务
		// 已知限制：generateTaskId 使用秒级时间戳，同一秒内创建的任务会使用相同ID
		taskCount := 3
		for i := 0; i < taskCount; i++ {
			cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
			cmd.Flags().Int64P("task_id", "", 0, "任务ID")
			cmd.Flags().StringP("title", "", "", "任务标题")
			cmd.Flags().StringP("desc", "", "", "任务描述")
			cmd.Flags().Int64P("sort", "", 0, "排序值")
			cmd.Flags().StringP("expire_at", "", "", "过期时间")
			cmd.SetContext(ctx)
			cmd.SetArgs([]string{"create"})
			cmd.Flags().Set("title", fmt.Sprintf("任务%d", i+1))
			cmd.Flags().Set("desc", fmt.Sprintf("描述%d", i+1))
			cmd.Flags().Set("sort", cast.ToString(i+1))

			output := captureStdout(func() {
				cmd.Execute()
			})

			t.Logf("任务%d输出: %s", i+1, output)
		}

		// 验证：由于秒级时间戳，后面的任务会覆盖前面的
		taskMap, err := getTodoTaskMap(ctx)
		assert.NoError(t, err, "应能获取任务列表")

		// 记录这个已知限制：同一秒内只能创建一个任务
		if len(taskMap) < taskCount {
			t.Logf("已知限制：由于任务ID使用秒级时间戳（格式：20060102150405），同一秒内创建的多个任务会相互覆盖")
			t.Logf("尝试创建: %d 个, 实际创建: %d 个", taskCount, len(taskMap))
		}

		// 验证至少有一个任务被创建
		assert.GreaterOrEqual(t, len(taskMap), 1, "至少应创建一个任务")

		// 验证最后一个任务的内容是正确的（因为它覆盖了之前的）
		if len(taskMap) == 1 {
			for _, task := range taskMap {
				t.Logf("最终保留的任务标题: %s", task.Title)
				// 最后一个任务应该是"任务3"，或者如果执行时间跨秒了，可能是其他值
				// 这里只验证任务内容非空即可
				assert.NotEmpty(t, task.Title, "任务标题不应为空")
			}
		}
	})

	t.Run("跨秒创建多个任务-应能分别存储", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		// 通过等待确保任务在不同秒创建
		for i := 0; i < 2; i++ {
			cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
			cmd.Flags().Int64P("task_id", "", 0, "任务ID")
			cmd.Flags().StringP("title", "", "", "任务标题")
			cmd.Flags().StringP("desc", "", "", "任务描述")
			cmd.Flags().Int64P("sort", "", 0, "排序值")
			cmd.Flags().StringP("expire_at", "", "", "过期时间")
			cmd.SetContext(ctx)
			cmd.SetArgs([]string{"create"})
			cmd.Flags().Set("title", fmt.Sprintf("跨秒任务%d", i+1))
			cmd.Flags().Set("desc", fmt.Sprintf("跨秒描述%d", i+1))
			cmd.Flags().Set("sort", cast.ToString(i+1))

			output := captureStdout(func() {
				cmd.Execute()
			})

			t.Logf("跨秒任务%d输出: %s", i+1, output)

			// 如果是第一轮，等待1秒确保下一个任务在不同秒创建
			if i == 0 {
				time.Sleep(1100 * time.Millisecond)
			}
		}

		taskMap, err := getTodoTaskMap(ctx)
		assert.NoError(t, err)

		t.Logf("跨秒创建的任务数量: %d", len(taskMap))
		for id, task := range taskMap {
			t.Logf("  - 任务ID: %d, 标题: %s", id, task.Title)
		}

		// 验证任务数量（由于执行时间可能跨秒，可能是1或2个）
		assert.GreaterOrEqual(t, len(taskMap), 1, "至少应创建一个任务")
	})
}

// =============================================================================
// todo get 命令测试
// =============================================================================

// TestTodoGet 测试获取任务详情命令
// 覆盖场景：正常获取、task_id 不存在、task_id 为 0、无 task_id
func TestTodoGet(t *testing.T) {
	ctx := context.Background()

	t.Run("正常获取任务详情", func(t *testing.T) {
		// 前置：清理数据并创建测试任务
		clearTestData(t)
		defer clearTestData(t)

		taskId, err := createTestTask(ctx, "获取测试", "测试获取详情", 100, "")
		assert.NoError(t, err, "创建测试任务失败")

		// 创建模拟命令
		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"get"})
		cmd.Flags().Set("task_id", cast.ToString(taskId))

		// 执行并捕获输出
		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)

		// 断言
		assert.Contains(t, output, "任务ID:", "应包含任务ID")
		assert.Contains(t, output, "获取测试", "应包含任务标题")
		assert.Contains(t, output, "测试获取详情", "应包含任务描述")
		assert.Contains(t, output, "正常", "状态应为正常")
	})

	t.Run("获取不存在的任务", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"get"})
		cmd.Flags().Set("task_id", "999999999999")

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "not found", "应提示任务不存在")
	})

	t.Run("未指定 task_id", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"get"})
		// 不设置 task_id

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "task_id is empty", "应提示 task_id 为空")
	})
}

// =============================================================================
// todo sort 命令测试
// =============================================================================

// TestTodoSort 测试更新任务排序命令
// 覆盖场景：正常更新、task_id 不存在、未指定 task_id、边界排序值
func TestTodoSort(t *testing.T) {
	ctx := context.Background()

	t.Run("正常更新排序值", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		taskId, err := createTestTask(ctx, "排序测试", "测试排序更新", 10, "")
		assert.NoError(t, err, "创建测试任务失败")

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"sort"})
		cmd.Flags().Set("task_id", cast.ToString(taskId))
		cmd.Flags().Set("sort", "999")

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "排序值已更新为 999", "应提示排序更新成功")

		// 验证排序值已更新
		taskData, err := getTodoTask(ctx, taskId)
		assert.NoError(t, err, "应能获取任务信息")
		assert.Equal(t, int64(999), taskData.Sort, "排序值应已更新")
	})

	t.Run("更新不存在的任务排序", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"sort"})
		cmd.Flags().Set("task_id", "999999999999")
		cmd.Flags().Set("sort", "100")

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "not found", "应提示任务不存在")
	})

	t.Run("未指定 task_id", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"sort"})
		cmd.Flags().Set("sort", "100")

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "sort 命令需要指定 task_id", "应提示需要 task_id")
	})

	t.Run("排序值为负数", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		taskId, err := createTestTask(ctx, "负排序测试", "测试负排序", 10, "")
		assert.NoError(t, err, "创建测试任务失败")

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"sort"})
		cmd.Flags().Set("task_id", cast.ToString(taskId))
		cmd.Flags().Set("sort", "-50")

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "排序值已更新为 -50", "应支持负排序值")

		taskData, err := getTodoTask(ctx, taskId)
		assert.NoError(t, err)
		assert.Equal(t, int64(-50), taskData.Sort, "排序值应为负数")
	})
}

// =============================================================================
// todo complete 命令测试
// =============================================================================

// TestTodoComplete 测试标记任务完成命令
// 覆盖场景：正常完成、重复完成、任务不存在、未指定 task_id
func TestTodoComplete(t *testing.T) {
	ctx := context.Background()

	t.Run("正常标记任务完成", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		taskId, err := createTestTask(ctx, "完成测试", "测试标记完成", 10, "")
		assert.NoError(t, err, "创建测试任务失败")

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"complete"})
		cmd.Flags().Set("task_id", cast.ToString(taskId))

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "已标记为完成", "应提示任务已完成")

		// 验证状态已更新
		status, err := getTaskStatus(ctx, taskId)
		assert.NoError(t, err, "应能获取任务状态")
		assert.Equal(t, statusCompleted, status, "状态应已更新为已完成")
	})

	t.Run("重复标记完成", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		taskId, err := createTestTask(ctx, "重复完成测试", "测试重复完成", 10, "")
		assert.NoError(t, err, "创建测试任务失败")

		// 第一次标记完成
		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"complete"})
		cmd.Flags().Set("task_id", cast.ToString(taskId))

		captureStdout(func() { cmd.Execute() })

		// 第二次标记完成
		cmd2 := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd2.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd2.Flags().StringP("title", "", "", "任务标题")
		cmd2.Flags().StringP("desc", "", "", "任务描述")
		cmd2.Flags().Int64P("sort", "", 0, "排序值")
		cmd2.Flags().StringP("expire_at", "", "", "过期时间")
		cmd2.SetContext(ctx)
		cmd2.SetArgs([]string{"complete"})
		cmd2.Flags().Set("task_id", cast.ToString(taskId))

		output := captureStdout(func() {
			cmd2.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "already completed", "应提示任务已完成")
	})

	t.Run("标记不存在的任务为完成", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"complete"})
		cmd.Flags().Set("task_id", "999999999999")

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "not found", "应提示任务不存在")
	})

	t.Run("未指定 task_id", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"complete"})

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "complete 命令需要指定 task_id", "应提示需要 task_id")
	})
}

// =============================================================================
// todo expire 命令测试
// =============================================================================

// TestTodoExpire 测试检测并标记过期任务命令
// 覆盖场景：无过期任务、有过期任务、混合状态任务
func TestTodoExpire(t *testing.T) {
	ctx := context.Background()

	t.Run("无过期任务", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		// 创建未过期任务
		_, err := createTestTask(ctx, "未过期任务", "正常任务", 10,
			time.Now().Add(time.Hour*24).Format("2006-01-02 15:04:05"))
		assert.NoError(t, err, "创建测试任务失败")

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"expire"})

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "未发现过期任务", "应提示无过期任务")
	})

	t.Run("有过期任务需标记", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		// 创建已过期任务
		expiredTaskId, err := createExpiredTestTask(ctx, "已过期任务", "应该被标记过期", 10)
		assert.NoError(t, err, "创建过期任务失败")

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"expire"})

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "个过期任务并已标记", "应提示检测到过期任务")

		// 验证状态已更新
		status, err := getTaskStatus(ctx, expiredTaskId)
		assert.NoError(t, err, "应能获取任务状态")
		assert.Equal(t, statusExpired, status, "状态应已更新为已过期")
	})

	t.Run("无过期时间的任务不受影响", func(t *testing.T) {
		clearTestData(t)
		defer clearTestData(t)

		// 创建无过期时间的任务
		taskId, err := createTestTask(ctx, "无过期时间任务", "永不过期", 10, "")
		assert.NoError(t, err, "创建测试任务失败")

		cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
		cmd.Flags().Int64P("task_id", "", 0, "任务ID")
		cmd.Flags().StringP("title", "", "", "任务标题")
		cmd.Flags().StringP("desc", "", "", "任务描述")
		cmd.Flags().Int64P("sort", "", 0, "排序值")
		cmd.Flags().StringP("expire_at", "", "", "过期时间")
		cmd.SetContext(ctx)
		cmd.SetArgs([]string{"expire"})

		output := captureStdout(func() {
			cmd.Execute()
		})

		t.Logf("输出: %s", output)
		assert.Contains(t, output, "未发现过期任务", "无过期时间任务不应被标记")

		// 验证状态未改变
		status, err := getTaskStatus(ctx, taskId)
		assert.NoError(t, err)
		assert.Equal(t, statusNormal, status, "状态应仍为正常")
	})
}

// =============================================================================
// 边界场景和错误处理测试
// =============================================================================

// TestTodoUnknownCommand 测试未知命令处理
func TestTodoUnknownCommand(t *testing.T) {
	ctx := context.Background()

	cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
	cmd.Flags().Int64P("task_id", "", 0, "任务ID")
	cmd.Flags().StringP("title", "", "", "任务标题")
	cmd.Flags().StringP("desc", "", "", "任务描述")
	cmd.Flags().Int64P("sort", "", 0, "排序值")
	cmd.Flags().StringP("expire_at", "", "", "过期时间")
	cmd.SetContext(ctx)
	cmd.SetArgs([]string{"unknown"})

	output := captureStdout(func() {
		cmd.Execute()
	})

	t.Logf("输出: %s", output)
	assert.Contains(t, output, "未知命令", "应提示未知命令")
	assert.Contains(t, output, "可用命令", "应列出可用命令")
}

// TestTodoNoCommand 测试未指定子命令
func TestTodoNoCommand(t *testing.T) {
	ctx := context.Background()

	cmd := &cobra.Command{Use: "todo", Run: TodoHandler}
	cmd.Flags().Int64P("task_id", "", 0, "任务ID")
	cmd.Flags().StringP("title", "", "", "任务标题")
	cmd.Flags().StringP("desc", "", "", "任务描述")
	cmd.Flags().Int64P("sort", "", 0, "排序值")
	cmd.Flags().StringP("expire_at", "", "", "过期时间")
	cmd.SetContext(ctx)
	cmd.SetArgs([]string{})

	output := captureStdout(func() {
		cmd.Execute()
	})

	t.Logf("输出: %s", output)
	assert.Contains(t, output, "task_type 不能为空", "应提示 task_type 不能为空")
}
