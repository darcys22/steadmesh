package api

import (
	"context"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/store"
)

func privateConversation(kind string) bool {
	return kind == store.ConvHuman || kind == store.ConvExternal
}

func (s *server) protectConsoleExecutions(ctx context.Context, executions ...*runtimeapi.ConsoleExecution) error {
	if s.ConsoleReviewPrivateChats {
		return nil
	}
	var ids []string
	for _, run := range executions {
		if run != nil && run.TriggerMessageID != "" {
			ids = append(ids, run.TriggerMessageID)
		}
	}
	private, err := s.Store.ConsolePrivateMessageIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, run := range executions {
		if run != nil && private[run.TriggerMessageID] {
			run.TriggerSummary = "private conversation (review disabled)"
			run.Error = ""
		}
	}
	return nil
}

func (s *server) protectExecutionList(ctx context.Context, executions []runtimeapi.ConsoleExecution) error {
	runs := make([]*runtimeapi.ConsoleExecution, len(executions))
	for i := range executions {
		runs[i] = &executions[i]
	}
	return s.protectConsoleExecutions(ctx, runs...)
}

func (s *server) protectSeatStatuses(ctx context.Context, seats []runtimeapi.ConsoleSeatStatus) error {
	runs := make([]*runtimeapi.ConsoleExecution, 0, len(seats))
	for _, seat := range seats {
		runs = append(runs, seat.Current)
	}
	return s.protectConsoleExecutions(ctx, runs...)
}
