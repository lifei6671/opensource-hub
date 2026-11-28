package github

import (
	"context"
	"fmt"
	"golang.org/x/time/rate"
	"math"
)

// ConfigureRate is applied at startup. Raising concurrency is deliberately unsupported.
func (c *Client) ConfigureRate(requestsPerSecond float64) error {
	if math.IsNaN(requestsPerSecond) || math.IsInf(requestsPerSecond, 0) || requestsPerSecond <= 0 || requestsPerSecond > 1 {
		return fmt.Errorf("GitHub request rate must be greater than zero and at most 1")
	}
	c.limiter.SetLimit(rate.Limit(requestsPerSecond))
	return nil
}

func (c *Client) RequestsPerSecond() float64 { return float64(c.limiter.Limit()) }

func Priority(ctx context.Context) int {
	priority, _ := ctx.Value(priorityKey{}).(int)
	return priority
}
