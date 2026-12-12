package svc

import (
	"testing"
	"time"
)

func TestCreationsBoundedShutdown(t *testing.T) {
	tasks := NewCreations()
	ctx, first, ok := tasks.Reserve()
	if !ok {
		t.Fatal("无法预留第一个任务")
	}
	_, second, ok := tasks.Reserve()
	if !ok {
		t.Fatal("无法预留第二个任务")
	}
	if _, _, ok = tasks.Reserve(); ok {
		t.Fatal("满载时仍接受新任务")
	}
	first()
	_, third, ok := tasks.Reserve()
	if !ok {
		t.Fatal("已释放的名额未复用")
	}
	stopped := make(chan struct{})
	go func() { tasks.Stop(); close(stopped) }()
	select {
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("未取消进行中的任务")
	}
	if _, _, ok = tasks.Reserve(); ok {
		t.Fatal("停止后仍接受新任务")
	}
	select {
	case <-stopped:
		t.Fatal("未等待在途任务")
	default:
	}
	second()
	third()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("无法停止创建任务")
	}
}
