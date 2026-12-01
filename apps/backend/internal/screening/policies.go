package screening

import (
	"context"
	"encoding/json"
)

func unmarshal(data []byte, target any) error { return json.Unmarshal(data, target) }

func (s *service) testPolicy(ctx context.Context, a identity, id string, cmd TestPolicyCommand) (*PolicyTestResult, error) {
	return s.gormTestPolicy(ctx, a, id, cmd)
}

func (s *service) activatePolicy(ctx context.Context, a identity, id string) (any, error) {
	return s.gormActivatePolicy(ctx, a, id)
}
