// Package main is a throwaway, single-owner simulation. It has no submitter,
// production socket, or path for enrolling an existing user session.
package main

import (
	"crypto/rand"
	"sync"

	"github.com/superlucky84/wmux/internal/controller"
)

type identity struct {
	owner, project string
	ref            controller.SessionRef
	binding        controller.Binding
}

type observation struct {
	automation                            int64
	who                                   identity
	sharing, paused, draft, normalPending bool
	policy                                int
	activity                              controller.Activity
}

// The simulation holds the original receipt out of band. Text resembling an ID
// never creates a receipt. A real provider still needs verified attribution.
type receipt struct {
	automation     int64
	who            identity
	event, request string
	generation     uint64
	policy         int
}

// One link per designer in one simulated dispatcher, not a distributed lock.
type link struct {
	mu                      sync.Mutex
	current                 receipt
	sent, halted, completed bool
}

func (l *link) connect(event, project string, who identity) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := who.binding
	if l.current.event != "" || event == "" || event == who.owner || project == "" || project != who.project {
		return false
	}
	if who.owner == "" || who.ref.SessionID == "" || who.ref.Epoch <= 0 || b.NativeConversationID == "" {
		return false
	}
	if b.TmuxServer == "" || b.PaneID == "" || b.PanePID <= 0 || b.PaneStarted == "" {
		return false
	}
	l.current = receipt{who: who, event: event, generation: l.current.generation + 1}
	l.sent, l.halted, l.completed = false, false, false
	return true
}

func (l *link) disconnect(event string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if event == "" || event != l.current.event {
		return false
	}
	l.current = receipt{generation: l.current.generation}
	l.sent, l.halted, l.completed = false, false, false
	return true
}

func (l *link) queue(event string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if event == "" || event != l.current.event || l.halted || l.current.request != "" {
		return false
	}
	l.current.request = rand.Text()
	l.completed = false
	return true
}

func (l *link) intervene() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.current.request != "" {
		l.halted = true
	}
}

func (l *link) hold(o observation) string {
	switch {
	case l.current.event == "":
		return "연결 해제"
	case l.halted || o.who != l.current.who || (l.sent && (o.policy != l.current.policy || o.automation != l.current.automation)):
		return "중단 · 연결 재확인 필요"
	case !o.sharing:
		return "원 관제탑 공유 꺼짐"
	case o.paused:
		return "원 관제탑 일시정지"
	case o.draft:
		return "입력 초안 있음"
	case o.normalPending:
		return "일반 지시 우선"
	case o.activity == controller.ActivityWorking:
		return "일반 대화 중"
	case o.activity == controller.ActivityWaitingInput:
		return "사용자 입력 대기"
	case o.activity == controller.ActivityWaitingPermission:
		return "권한 확인 대기"
	case o.activity != controller.ActivityIdle:
		return "상태 미확인"
	}
	return ""
}

func (l *link) status(o observation) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if reason := l.hold(o); reason != "" {
		return reason
	}
	if l.sent {
		return "설계 요청 처리 중 · 명시적 응답 대기"
	}
	if l.current.request != "" {
		return "모의 전달 가능"
	}
	if l.completed {
		return "설계 응답 1회 확인"
	}
	return "연결됨 · 요청 없음"
}

func (l *link) start(o observation) (receipt, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if o.who != l.current.who {
		l.halted = true
	}
	if l.hold(o) != "" || l.sent || l.current.request == "" {
		return receipt{}, false
	}
	l.current.automation = o.automation
	l.current.policy = o.policy
	l.sent = true
	return l.current, true
}

func (l *link) accept(o observation, r receipt, explicit bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.sent {
		return false
	}
	if l.hold(o) != "" {
		l.halted = true
		return false
	}
	if !explicit || r != l.current {
		return false
	}
	l.sent = false
	l.completed = true
	l.current.request = ""
	return true
}
