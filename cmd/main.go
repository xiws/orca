package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

func main() {
	// 演示读写锁（sync.RWMutex）：
	//   - 初始化一个 int 数组
	//   - 一个 goroutine 一直读（RLock），
	//   - 一个手动触发的写（Lock），
	//   - 写锁期间读会停下。
	// 初始化一个 int 数组
	// 初始化一个 int 数组
	scores := []int{10, 20, 30, 40, 50}

	var rw sync.RWMutex
	var wg sync.WaitGroup

	stop := make(chan struct{})
	enterSignal := make(chan struct{}, 1) // 每次按回车发一个信号

	// ---------- 读 goroutine：一直读 ----------
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				fmt.Println("[读] 收到停止信号，退出")
				return
			default:
				rw.RLock()
				fmt.Printf("[读] %s 读取: %v\n",
					time.Now().Format("15:04:05.000"), scores)
				rw.RUnlock()
				// 短睡眠，让写锁到来时读能很快撞上 RLock 被挡
				select {
				case <-stop:
					fmt.Println("[读] 收到停止信号，退出")
					return
				case <-time.After(100 * time.Millisecond):
				}
			}
		}
	}()

	// ---------- 写控制 goroutine：两阶段状态机 ----------
	// 阶段 0：没拿写锁；阶段 1：已拿写锁
	wg.Add(1)
	go func() {
		defer wg.Done()
		holding := false // 是否正持有写锁

		for {
			select {
			case <-stop:
				if holding {
					rw.Unlock()
					fmt.Println("[写] 退出前释放写锁")
				}
				fmt.Println("[写] 收到停止信号，退出")
				return
			case <-enterSignal:
				if !holding {
					// 第一阶段：获取写锁
					fmt.Println("[写] >>> 第一次回车：准备获取写锁...")
					rw.Lock()
					holding = true
					fmt.Println("[写] 已获取写锁（读现在被卡住，再按回车释放）")
				} else {
					// 第二阶段：释放写锁
					fmt.Println("[写] >>> 第二次回车：准备释放写锁...")
					// 模拟一次写操作（可选）
					for i := range scores {
						scores[i] *= 2
					}
					fmt.Printf("[写] 修改完成: %v\n", scores)
					rw.Unlock()
					holding = false
					fmt.Println("[写] 已释放写锁（读恢复）")
				}
			}
		}
	}()

	// ---------- 键盘监听 goroutine ----------
	wg.Add(1)
	go func() {
		defer wg.Done()
		reader := bufio.NewReader(os.Stdin)
		fmt.Println(">>> 按【回车】第 1 次=获取写锁，第 2 次=释放写锁；输入 q 回车退出")
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				close(stop)
				return
			}
			cmd := strings.TrimSpace(line)
			if cmd == "q" || cmd == "Q" {
				fmt.Println(">>> 收到 q，准备退出")
				close(stop)
				return
			}
			if cmd == "" {
				select {
				case enterSignal <- struct{}{}:
					fmt.Println(">>> 已发送回车信号")
				default:
					fmt.Println(">>> 信号排队中，忽略本次")
				}
			}
		}
	}()

	wg.Wait()
	fmt.Println("测试结束")
}
