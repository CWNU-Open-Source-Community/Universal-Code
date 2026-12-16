package llm

const (
	streamTextBatchBytes     = 64
	streamArgumentBatchBytes = 512
)

// A cursor publishes complete fragments from one validated, append-only item.
// Keep the first updates immediate and bound the subsequent public event rate
// independently of how finely the provider splits a UTF-8 string.
type streamDeltaCursor struct {
	offset  int
	updates int
}

func (c *streamDeltaCursor) ready(total, batchBytes int) bool {
	return total > c.offset && (c.updates < 2 || total-c.offset >= batchBytes)
}

func (c *streamDeltaCursor) take(data string, batchBytes int, final bool) string {
	return data[c.takeStart(len(data), batchBytes, final):]
}

// takeStart also supports byte buffers without copying the published prefix.
func (c *streamDeltaCursor) takeStart(total, batchBytes int, final bool) int {
	if total <= c.offset || (!final && !c.ready(total, batchBytes)) {
		return total
	}
	start := c.offset
	c.offset = total
	c.updates++
	return start
}
