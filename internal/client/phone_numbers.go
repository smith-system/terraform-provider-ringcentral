package client

import (
	"context"
	"sync"
)

const phoneNumbersPath = AccountV2 + "/phone-numbers"

type phoneNumberCache struct {
	mu     sync.Mutex
	loaded bool
	list   []PhoneNumber
	index  map[ID]int
}

func clonePhoneNumber(n PhoneNumber) PhoneNumber {
	if n.Primary != nil {
		primary := *n.Primary
		n.Primary = &primary
	}
	if n.Extension != nil {
		ext := *n.Extension
		n.Extension = &ext
	}
	return n
}

// load fills the cache with one paged list call; the caller holds the lock, so parallel readers wait for it.
func (p *phoneNumberCache) load(ctx context.Context, c *Client) error {
	if p.loaded {
		return nil
	}
	list, err := List[PhoneNumber](ctx, c, phoneNumbersPath, GroupHeavy, 1000)
	if err != nil {
		return err
	}
	p.list = list
	p.index = make(map[ID]int, len(list))
	for i := range list {
		p.index[list[i].ID] = i
	}
	p.loaded = true
	return nil
}

// PhoneNumbers returns every phone number of the account, read once per client and then served from memory.
func (c *Client) PhoneNumbers(ctx context.Context) ([]PhoneNumber, error) {
	c.numbers.mu.Lock()
	defer c.numbers.mu.Unlock()
	if err := c.numbers.load(ctx, c); err != nil {
		return nil, err
	}
	out := make([]PhoneNumber, 0, len(c.numbers.list))
	for _, n := range c.numbers.list {
		out = append(out, clonePhoneNumber(n))
	}
	return out, nil
}

// PhoneNumber returns one phone number from the shared list, or nil when the account does not have it.
func (c *Client) PhoneNumber(ctx context.Context, id string) (*PhoneNumber, error) {
	c.numbers.mu.Lock()
	defer c.numbers.mu.Unlock()
	if err := c.numbers.load(ctx, c); err != nil {
		return nil, err
	}
	i, ok := c.numbers.index[ID(id)]
	if !ok {
		return nil, nil
	}
	n := clonePhoneNumber(c.numbers.list[i])
	return &n, nil
}

// ForgetPhoneNumbers drops the shared list so that the next read fetches it again.
func (c *Client) ForgetPhoneNumbers() {
	c.numbers.mu.Lock()
	defer c.numbers.mu.Unlock()
	c.numbers.loaded, c.numbers.list, c.numbers.index = false, nil, nil
}

// FreshPhoneNumber reads one number straight from the API, bypassing the shared list; nil means the single read does not know it.
func (c *Client) FreshPhoneNumber(ctx context.Context, id string) (*PhoneNumber, error) {
	var out PhoneNumber
	if err := c.Get(ctx, Account+"/phone-number/"+id, GroupLight, &out); err != nil {
		if IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &out, nil
}

// AssignPhoneNumber assigns a number and keeps the shared list in step with what was written.
func (c *Client) AssignPhoneNumber(ctx context.Context, id string, body PhoneNumberAssignment) (*PhoneNumber, error) {
	var out PhoneNumber
	if err := c.Patch(ctx, phoneNumbersPath+"/"+id, GroupMedium, body, &out); err != nil {
		c.ForgetPhoneNumbers()
		return nil, err
	}
	c.numbers.mu.Lock()
	defer c.numbers.mu.Unlock()
	merged := PhoneNumber{ID: ID(id)}
	i, cached := c.numbers.index[ID(id)]
	if cached {
		merged = clonePhoneNumber(c.numbers.list[i])
	}
	overlay := func(dst *string, values ...string) {
		for _, v := range values {
			if v != "" {
				*dst = v
				return
			}
		}
	}
	overlay(&merged.PhoneNumber, out.PhoneNumber)
	overlay(&merged.Type, out.Type, body.Type)
	overlay(&merged.UsageType, out.UsageType, body.UsageType)
	overlay(&merged.TollType, out.TollType)
	overlay(&merged.Status, out.Status)
	overlay(&merged.Label, out.Label)
	switch {
	case out.Extension != nil:
		merged.Extension = out.Extension
	case body.Extension != nil:
		merged.Extension = &NamedRef{ID: body.Extension.ID}
	default:
		merged.Extension = nil
	}
	if cached {
		c.numbers.list[i] = clonePhoneNumber(merged)
	}
	return &merged, nil
}
