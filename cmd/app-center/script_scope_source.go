package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"google.golang.org/grpc"

	"iwut-app-center/internal/adapter/auth"
	"iwut-app-center/internal/adapter/mongo"
	"iwut-app-center/internal/script/usecase"
)

type scriptScopeSourceRunner struct {
	worker *usecase.ScopeSourceWorker
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func provideScriptScopeSourceRunner(repository *mongo.ScriptScopeSourceRepository, conn *grpc.ClientConn) *scriptScopeSourceRunner {
	client := auth.NewGRPCScriptScopeSource(conn)
	return &scriptScopeSourceRunner{worker: usecase.NewScopeSourceWorker(repository, client, client)}
}

func (runner *scriptScopeSourceRunner) Start(context.Context) error {
	ctx, cancel := context.WithCancel(context.Background())
	runner.cancel = cancel
	runner.wg.Add(1)
	go func() {
		defer runner.wg.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				attempt, cancelAttempt := context.WithTimeout(ctx, 20*time.Second)
				_, err := runner.worker.RunOne(attempt, now.UTC())
				cancelAttempt()
				if err != nil && ctx.Err() == nil {
					slog.Error("script scope source synchronization unavailable")
				}
			}
		}
	}()
	runner.wg.Add(1)
	go func() {
		defer runner.wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		cursor := ""
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				attempt, cancelAttempt := context.WithTimeout(ctx, 30*time.Second)
				next, err := runner.worker.ReconcileConfirmed(attempt, cursor, now.UTC())
				cancelAttempt()
				cursor = next
				if err != nil && ctx.Err() == nil {
					slog.Error("script scope source receipt reconciliation unavailable")
				}
			}
		}
	}()
	return nil
}

func (runner *scriptScopeSourceRunner) Stop(context.Context) error {
	if runner.cancel != nil {
		runner.cancel()
	}
	runner.wg.Wait()
	return nil
}
