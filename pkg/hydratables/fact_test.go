package hydratables

import "testing"

func explicit(dim, mem string) ExplicitMember {
	var m ExplicitMember
	m.Dimension.Href = dim
	m.Member.Href = mem
	return m
}

func typed(dim string, values map[string]string) TypedMember {
	var m TypedMember
	m.Dimension.Href = dim
	m.TypedMembersMap = values
	return m
}

func baseContext(id string) Context {
	var c Context
	c.ID = id
	c.Entity.Identifier.Scheme = "http://www.sec.gov/CIK"
	c.Entity.Identifier.CharData = "0000001"
	c.Period.Duration.StartDate = "2025-01-01"
	c.Period.Duration.EndDate = "2025-12-31"
	return c
}

func TestIsContextEqual(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(a, b *Context)
		want   bool
	}{
		{"identical with different IDs", func(a, b *Context) {}, true},
		{"explicit members reordered", func(a, b *Context) {
			a.Entity.Segment.ExplicitMembers = []ExplicitMember{explicit("d1", "m1"), explicit("d2", "m2")}
			b.Entity.Segment.ExplicitMembers = []ExplicitMember{explicit("d2", "m2"), explicit("d1", "m1")}
		}, true},
		{"explicit member href differs", func(a, b *Context) {
			a.Entity.Segment.ExplicitMembers = []ExplicitMember{explicit("d1", "m1")}
			b.Entity.Segment.ExplicitMembers = []ExplicitMember{explicit("d1", "m2")}
		}, false},
		{"explicit member QName prefix ignored", func(a, b *Context) {
			ma, mb := explicit("d1", "m1"), explicit("d1", "m1")
			ma.Member.CharData, mb.Member.CharData = "a:M1", "b:M1"
			a.Scenario.ExplicitMembers = []ExplicitMember{ma}
			b.Scenario.ExplicitMembers = []ExplicitMember{mb}
		}, true},
		{"entity differs", func(a, b *Context) {
			b.Entity.Identifier.CharData = "0000002"
		}, false},
		{"instant differs", func(a, b *Context) {
			a.Period.Instant.CharData = "2025-12-31"
		}, false},
		{"duration differs", func(a, b *Context) {
			b.Period.Duration.EndDate = "2025-06-30"
		}, false},
		{"typed members reordered", func(a, b *Context) {
			a.Entity.Segment.TypedMembers = []TypedMember{typed("t1", map[string]string{"x": "1"}), typed("t2", map[string]string{"y": "2"})}
			b.Entity.Segment.TypedMembers = []TypedMember{typed("t2", map[string]string{"y": "2"}), typed("t1", map[string]string{"x": "1"})}
		}, true},
		{"typed member value differs", func(a, b *Context) {
			a.Entity.Segment.TypedMembers = []TypedMember{typed("t1", map[string]string{"x": "1"})}
			b.Entity.Segment.TypedMembers = []TypedMember{typed("t1", map[string]string{"x": "2"})}
		}, false},
		{"duplicate vs distinct explicit members", func(a, b *Context) {
			a.Entity.Segment.ExplicitMembers = []ExplicitMember{explicit("d1", "m1"), explicit("d1", "m1")}
			b.Entity.Segment.ExplicitMembers = []ExplicitMember{explicit("d1", "m1"), explicit("d2", "m2")}
		}, false},
		{"segment vs scenario", func(a, b *Context) {
			a.Entity.Segment.ExplicitMembers = []ExplicitMember{explicit("d1", "m1")}
			b.Scenario.ExplicitMembers = []ExplicitMember{explicit("d1", "m1")}
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := baseContext("c1"), baseContext("c2")
			tt.mutate(&a, &b)
			if got := isContextEqual(a, b); got != tt.want {
				t.Errorf("isContextEqual(a, b) = %v, want %v", got, tt.want)
			}
			if got := isContextEqual(b, a); got != tt.want {
				t.Errorf("isContextEqual(b, a) = %v, want %v", got, tt.want)
			}
		})
	}
}
