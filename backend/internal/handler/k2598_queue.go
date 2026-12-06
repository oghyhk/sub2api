package handler

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/gin-gonic/gin"
)

const k2598SlotWait = 10 * time.Minute

func k2598QueuedGPT(c *gin.Context) bool {
	return domain.K2598PolicyEnabled() && domain.K2598GPTModel(c.GetString(opsModelKey))
}

func k2598WSWaitResult(release func(), err error) (func(), bool, error) {
	var timeout *ConcurrencyError
	if errors.As(err, &timeout) && timeout.IsTimeout {
		return nil, false, nil
	}
	return release, err == nil, err
}

func (h *OpenAIGatewayHandler) acquireK2598WSUserSlot(c *gin.Context, ctx context.Context, id int64, limit int, keyID int64) (func(), bool, error) {
	if !k2598QueuedGPT(c) {
		return h.concurrencyHelper.TryAcquireUserSlotForAPIKey(ctx, id, limit, keyID)
	}
	release, err := h.concurrencyHelper.waitForSlotWithPingTimeout(c, "user", id, limit, k2598SlotWait, false, nil, true)
	if err == nil {
		release = h.concurrencyHelper.withAPIKeySlot(ctx, keyID, release)
	}
	return k2598WSWaitResult(release, err)
}

func (h *OpenAIGatewayHandler) acquireK2598WSAccountSlot(c *gin.Context, ctx context.Context, id int64, limit int) (func(), bool, error) {
	if !k2598QueuedGPT(c) {
		return h.concurrencyHelper.TryAcquireAccountSlot(ctx, id, limit)
	}
	return k2598WSWaitResult(h.concurrencyHelper.AcquireAccountSlotWithWaitTimeout(c, id, limit, k2598SlotWait, false, nil))
}
