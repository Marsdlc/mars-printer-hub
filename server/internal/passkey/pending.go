package passkey

import (
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const (
	challengeTTL       = 5 * time.Minute
	maxPending         = 1024
	maxCredentialBytes = 2 << 20
)

type pending struct {
	session  *webauthn.SessionData
	userID   types.ID
	nickname string
	expires  time.Time
}

// 登录和注册分开计数。匿名请求只能占用有限空间，也不能挤掉已登录用户的注册请求。
type challenges struct {
	mu      sync.Mutex
	entries map[string]pending
}

func (p pending) size() int {
	n := len(p.session.RelyingPartyID) + len(p.nickname)
	for _, id := range p.session.AllowedCredentialIDs {
		n += cap(id) + 24
	}
	return n
}

func (c *challenges) put(p pending, now time.Time) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]pending{}
	}
	total := p.size()
	for id, v := range c.entries {
		if !now.Before(v.expires) {
			delete(c.entries, id)
			continue
		}
		total += v.size()
	}
	if len(c.entries) >= maxPending || total > maxCredentialBytes {
		return "", api.ErrTooMany
	}
	id := uuid.NewString()
	p.expires = now.Add(challengeTTL)
	c.entries[id] = p
	return id, nil
}

// 校验失败也不允许重试同一个挑战。注册请求只有本人可以取走。
func (c *challenges) take(id string, now time.Time, owner types.ID, registration bool) (pending, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.entries[id]
	if !ok || !now.Before(p.expires) {
		delete(c.entries, id)
		if registration {
			return pending{}, api.Fail(api.CodeNotFound, "Passkey 注册请求不存在或已过期")
		}
		return pending{}, api.Fail(api.CodeNotFound, "Passkey 登录请求不存在或已过期")
	}
	if registration && owner != p.userID {
		return pending{}, api.Fail(api.CodeNoAuth, "无权操作该 Passkey 注册请求")
	}
	delete(c.entries, id)
	return p, nil
}
