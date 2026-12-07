package ledger

import (
	"errors"
	"testing"
)

func TestMemoryFactsSupportScopeForgetAndProvenance(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	m1, err := l.Remember("shared", "the owner likes Go", "thread:t1")
	if err != nil {
		t.Fatal(err)
	}
	m2, err := l.Remember("compita:ana", "Ana prefers short answers", "file:MEMORY.md")
	if err != nil {
		t.Fatal(err)
	}
	got, err := l.ListMemories("compita:ana")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Fact != m1.Fact || got[1].Fact != m2.Fact {
		t.Fatalf("scoped memories = %+v", got)
	}
	if err := l.ForgetMemory("compita:ana", m1.ID); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("forgetting another scope's fact = %v, want ErrMemoryNotFound", err)
	}
	if err := l.ForgetMemory("compita:ana", m2.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.ForgetAllMemories("shared"); err != nil {
		t.Fatal(err)
	}
	shared, err := l.ListMemories("shared")
	if err != nil {
		t.Fatal(err)
	}
	if len(shared) != 0 {
		t.Fatalf("shared memory remained after forget-all: %+v", shared)
	}
}

func TestApprovalReceiptsSeparateDecisionFromExecution(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	receipt, err := l.RecordApprovalReceipt("ana", "cron", "exec", "allow_once", "denied", "owner deny")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Decision != "allow_once" || receipt.Execution != "denied" {
		t.Fatalf("approval receipt = %+v", receipt)
	}
	got, err := l.ListApprovalReceipts("ana")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Decision != "allow_once" || got[0].Execution != "denied" {
		t.Fatalf("approval receipt list = %+v", got)
	}
}
