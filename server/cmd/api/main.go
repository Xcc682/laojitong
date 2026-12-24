package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // 内嵌时区数据库，保证 Windows 无 GOROOT 时也能加载 Asia/Shanghai

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"laojitong/internal/app"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[laojitong] ")

	cfg, err := app.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1) PostgreSQL：启动时等待就绪（最长 60 秒，每 2 秒重试一次）
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("DATABASE_URL 格式错误: %v", err)
	}
	poolCfg.MaxConns = 24
	var pool *pgxpool.Pool
	deadline := time.Now().Add(60 * time.Second)
	for {
		p, perr := pgxpool.NewWithConfig(ctx, poolCfg)
		if perr == nil {
			if pingErr := p.Ping(ctx); pingErr == nil {
				pool = p
				break
			} else {
				p.Close()
				err = pingErr
			}
		} else {
			err = perr
		}
		if time.Now().After(deadline) {
			log.Fatalf("无法连接 PostgreSQL: %v", err)
		}
		log.Printf("等待 PostgreSQL 就绪: %v", err)
		time.Sleep(2 * time.Second)
	}
	defer pool.Close()

	// 2) Redis（动态码/频率限制）。Redis 暂不可用不阻止启动：码接口会明确返回 503，恢复后自动可用。
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})
	if rerr := rdb.Ping(ctx).Err(); rerr != nil {
		log.Printf("警告：Redis 暂不可用（%v），动态码相关接口将返回 503 直到 Redis 恢复", rerr)
	} else {
		log.Printf("Redis 已连接: %s (db=%d)", cfg.RedisAddr, cfg.RedisDB)
	}

	a := &app.App{Cfg: cfg, DB: pool, RDB: rdb, Loc: cfg.Location}

	// 3) 建表 + 演示数据
	if err := app.Migrate(ctx, pool); err != nil {
		log.Fatalf("数据库迁移失败: %v", err)
	}
	if cfg.AutoSeed {
		created, serr := a.SeedIfEmpty(ctx)
		if serr != nil {
			log.Fatalf("写入演示数据失败: %v", serr)
		}
		if created {
			log.Printf("已写入演示数据（学期 %s，规则 %s）", app.TermIDNow(a), app.RuleVersion)
		}
		// 保证演示环境随时有一场“正在签到”的现场场次（若已有未结束的 in/out 场次则跳过）
		added, lerr := a.EnsureLiveSample(ctx)
		if lerr != nil {
			log.Printf("补充现场演示场次失败（不影响启动）: %v", lerr)
		} else if added {
			log.Printf("已补充一场正在签到的现场演示场次")
		}
	}

	// 4) 后台兜底：定时把超窗场次自动结场（任何请求也会触发同一幂等逻辑）
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := a.Sweep(ctx); err != nil {
					log.Printf("自动结场巡检失败: %v", err)
				}
			}
		}
	}()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           a.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("劳纪通 API 已启动: http://%s/api/v1 （健康检查 /api/v1/health）", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常退出: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	log.Printf("收到退出信号，正在优雅关闭...")
	cancel()
	shutdownCtx, sc := context.WithTimeout(context.Background(), 5*time.Second)
	defer sc()
	_ = srv.Shutdown(shutdownCtx)
	_ = rdb.Close()
}
