package queue

import (
	"context"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

func TestNamespacedQueueRedisACL(t *testing.T) {
	addr := os.Getenv("DUJIAO_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("requires a disposable Redis instance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	admin := redis.NewClient(&redis.Options{Addr: addr})
	defer admin.Close()
	const prefix = "dujiao_test:"
	const username, password = "dujiao_test", "local-test-password"
	if err := admin.Do(ctx, "ACL", "SETUSER", username, "reset", "on", ">"+password,
		"+@all", "-@dangerous", "~"+prefix+"*", "&"+prefix+"*").Err(); err != nil {
		t.Fatal(err)
	}
	defer admin.Do(context.Background(), "ACL", "DELUSER", username)
	options, serverConfig := BuildServerConfig(&config.QueueConfig{
		Host: host, Port: port, Username: username, Password: password, KeyPrefix: prefix,
	})
	client := asynq.NewClient(options)
	defer client.Close()
	broker := options.MakeRedisClient().(redis.UniversalClient)
	defer broker.Close()
	if err := broker.Set(ctx, "other-service:forbidden", "value", 0).Err(); err == nil {
		t.Fatal("the test ACL allowed an out-of-namespace write")
	}
	cancelSub := broker.Subscribe(ctx, "asynq:cancel")
	defer cancelSub.Close()
	if _, err := cancelSub.Receive(ctx); err != nil {
		t.Fatal(err)
	}
	if err := broker.Publish(ctx, "asynq:cancel", "task-id").Err(); err != nil {
		t.Fatal(err)
	}
	if message, err := cancelSub.ReceiveMessage(ctx); err != nil || message.Channel != prefix+"asynq:cancel" {
		t.Fatalf("unexpected cancellation event: %v", err)
	}

	processed := make(chan string, 1)
	mux := asynq.NewServeMux()
	mux.HandleFunc("test", func(_ context.Context, task *asynq.Task) error {
		processed <- string(task.Payload())
		return nil
	})
	serverConfig.TaskCheckInterval = 100 * time.Millisecond
	server := asynq.NewServer(options, serverConfig)
	if err := server.Start(mux); err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown()
	info, err := client.EnqueueContext(ctx, asynq.NewTask("test", []byte("asynq:payload")), asynq.Retention(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case payload := <-processed:
		if payload != "asynq:payload" {
			t.Fatal("the task payload was modified")
		}
	case <-ctx.Done():
		t.Fatal("the worker could not read the task through the ACL")
	}
	inspector := asynq.NewInspector(options)
	defer inspector.Close()
	task, err := inspector.GetTaskInfo(info.Queue, info.ID)
	if err != nil || task.ID != info.ID {
		t.Fatalf("unable to read a task through namespaced Lua arguments: %v", err)
	}
	if keys, err := admin.Keys(ctx, "asynq:*").Result(); err != nil || len(keys) != 0 {
		t.Fatalf("unexpected unscoped queue keys: %v (%v)", keys, err)
	}
}
