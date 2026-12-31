package audit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
)

func TestIntegrityRemembersTheLastCompleteWalk(t *testing.T) {
	var res VerifyResult
	var fail error
	i := &Integrity{
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Verify: func(context.Context) (VerifyResult, error) { return res, fail },
	}
	ctx := context.Background()
	for _, step := range []struct {
		name   string
		res    VerifyResult
		fail   error
		broken bool
	}{
		{"íntegra", VerifyResult{Valid: true}, nil, false},
		{"registro alterado", VerifyResult{FirstBroken: &Problem{Seq: 7}}, nil, true},
		{"banco fora do ar não apaga o problema", VerifyResult{}, errors.New("sem banco"), true},
		{"restaurada", VerifyResult{Valid: true}, nil, false},
		{"banco fora do ar não inventa problema", VerifyResult{}, errors.New("sem banco"), false},
	} {
		res, fail = step.res, step.fail
		i.Round(ctx)
		if got := i.Check(ctx) != nil; got != step.broken {
			t.Errorf("%s: quebrada = %v, esperado %v", step.name, got, step.broken)
		}
	}
}
