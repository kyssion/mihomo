package provider

import (
	"testing"
)

func TestHealthCheckStatusProgress(t *testing.T) {
	hc := &HealthCheck{}
	hc.beginStatus()
	hc.addTasks(3)
	hc.taskDone(true)
	hc.taskDone(false)

	status := hc.Status()
	if !status.Running || status.Total != 3 || status.Completed != 2 || status.Success != 1 || status.Failed != 1 {
		t.Fatalf("unexpected running status: %+v", status)
	}
	if status.StartedAt == nil || status.FinishedAt != nil {
		t.Fatalf("unexpected timestamps while running: %+v", status)
	}

	hc.taskDone(true)
	hc.finishStatus()
	status = hc.Status()
	if status.Running || status.Completed != 3 || status.Success != 2 || status.Failed != 1 || status.FinishedAt == nil {
		t.Fatalf("unexpected finished status: %+v", status)
	}
}
