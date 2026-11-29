package runview

import "testing"

func TestPipelineCacheDecode(t *testing.T) {
	t.Parallel()
	if c := pipelineCache(""); c.State != CacheUnknown {
		t.Errorf("empty = %+v", c)
	}
	if c := pipelineCache("{bad"); c.State != CacheUnknown {
		t.Errorf("malformed = %+v", c)
	}
	c := pipelineCache(`{"state":"partial","key":"k","miss_step":"s","cached":1,"vertices":2}`)
	if c.State != CachePartial || c.Cached != 1 || c.Vertices != 2 || c.MissStep != "s" {
		t.Errorf("decoded = %+v", c)
	}
	if c := pipelineCache(`{"state":"weird"}`); c.State != CacheUnknown {
		t.Errorf("unknown state = %+v", c)
	}
}
