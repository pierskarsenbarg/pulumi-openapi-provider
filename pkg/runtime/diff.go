package runtime

import (
	"context"
	"fmt"

	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

// computeDiff compares old state with new inputs and returns changed properties.
func computeDiff(_ context.Context, req p.DiffRequest) (p.DiffResponse, error) {
	detailed := map[string]p.PropertyDiff{}

	for key, newVal := range req.Inputs.All() {
		oldVal, hasOld := req.State.GetOk(key)
		if !hasOld || !valuesEqual(oldVal, newVal) {
			detailed[key] = p.PropertyDiff{Kind: p.Update}
		}
	}

	for key := range req.State.All() {
		if _, exists := req.Inputs.GetOk(key); !exists {
			detailed[key] = p.PropertyDiff{Kind: p.Delete}
		}
	}

	return p.DiffResponse{
		HasChanges:   len(detailed) > 0,
		DetailedDiff: detailed,
	}, nil
}

func valuesEqual(a, b property.Value) bool {
	return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
}
