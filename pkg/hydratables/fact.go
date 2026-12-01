package hydratables

import (
	"maps"
	"strings"

	myarcs "github.com/joshuanario/arcs"
	"joshuanario.com/hyperfacts/internal/graph"
	"joshuanario.com/hyperfacts/pkg/attr"
)

type Fact struct {
	Href       string
	ID         string
	ContextRef string
	UnitRef    string
	Precision  Precision
	IsNil      bool
	XMLInner   string
}

func (h *Hydratable) FindEquivalentFact(href string, context Context) *Fact {
	for _, ins := range h.Instances {
		for _, fact := range ins.Facts {
			if fact.Href == href {
				factualContext := getContext(&ins, fact.ContextRef)
				if factualContext != nil && isContextEqual(context, *factualContext) {
					return &fact
				}
			}
		}
	}
	return nil
}

func getContext(instance *Instance, contextRef string) *Context {
	for _, context := range instance.Contexts {
		if context.ID == contextRef {
			return &context
		}
	}
	return nil
}

// isContextEqual reports whether two contexts are equivalent: same entity,
// same period, and the same explicit and typed members (order-insensitive)
// in both segment and scenario. Context IDs and QName prefixes are ignored.
func isContextEqual(a, b Context) bool {
	return a.Entity.Identifier == b.Entity.Identifier &&
		a.Period == b.Period &&
		isDimensionContextEqual(a.Entity.Segment, b.Entity.Segment) &&
		isDimensionContextEqual(a.Scenario, b.Scenario)
}

func isDimensionContextEqual(a, b DimensionContext) bool {
	if len(a.ExplicitMembers) != len(b.ExplicitMembers) || len(a.TypedMembers) != len(b.TypedMembers) {
		return false
	}

	counts := make(map[[2]string]int, len(a.ExplicitMembers))
	for _, m := range a.ExplicitMembers {
		counts[[2]string{m.Dimension.Href, m.Member.Href}]++
	}
	for _, m := range b.ExplicitMembers {
		key := [2]string{m.Dimension.Href, m.Member.Href}
		if counts[key] == 0 {
			return false
		}
		counts[key]--
	}

	used := make([]bool, len(b.TypedMembers))
	for _, ta := range a.TypedMembers {
		found := false
		for j, tb := range b.TypedMembers {
			if !used[j] && ta.Dimension.Href == tb.Dimension.Href && maps.Equal(ta.TypedMembersMap, tb.TypedMembersMap) {
				used[j] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func fnoteArcs(fnoteArcs []FootnoteArc) []myarcs.Arc {
	ret := make([]myarcs.Arc, 0, len(fnoteArcs))
	for i, fnoteArc := range fnoteArcs {
		ret = append(ret, myarcs.Arc{
			Arcrole: fnoteArc.Arcrole,
			Order:   float64(i),
			From:    fnoteArc.From,
			To:      fnoteArc.To,
		})
	}
	return ret
}

func (h *Hydratable) GetFootnotes(fact *Fact) []*Footnote {
	if fact == nil {
		return make([]*Footnote, 0)
	}
	for _, instance := range h.Instances {
		for _, footnoteLink := range instance.FootnoteLinks {
			arcs := footnoteLink.FootnoteArcs
			fnoteArcs := fnoteArcs(arcs)
			root := graph.Tree(fnoteArcs, attr.FactFootnoteArcrole)
			ret := make([]*Footnote, 0, len(arcs))
			if len(root.Children) <= 0 {
				return nil
			}
			for _, child := range root.Children {
				href := mapFnoteLocatorToHref(&instance, child.Locator)
				locatedID := href
				pos := strings.LastIndex(href, "#")
				if pos > -1 {
					adjustedPos := pos + 1
					if adjustedPos < len(href) {
						locatedID = href[adjustedPos:]
					}
				}
				if locatedID == fact.ID {
					for _, grandchild := range child.Children {
						footnoteHref := mapFnoteLocatorToHref(&instance, grandchild.Locator)
						locatedFnoteID := footnoteHref
						pos := strings.LastIndex(footnoteHref, "#")
						if pos > -1 {
							adjustedPos := pos + 1
							if adjustedPos < len(footnoteHref) {
								locatedFnoteID = footnoteHref[adjustedPos:]
							}
						}
						locatedFootnote := h.FindFootnote(locatedFnoteID)
						if locatedFootnote != nil {
							ret = append(ret, locatedFootnote)
						}
					}
					return ret
				}
			}
		}
	}
	return nil
}

func mapFnoteLocatorToHref(instance *Instance, locator string) string {
	footnoteLinks := instance.FootnoteLinks
	for _, footnoteLink := range footnoteLinks {
		for _, loc := range footnoteLink.Locs {
			if loc.Label == locator {
				i := strings.Index(loc.Href, "#")
				if i >= 0 {
					return loc.Href
				}
			}
		}
	}
	return "#" + locator
}

func (h *Hydratable) FindFootnote(id string) *Footnote {
	for _, ins := range h.Instances {
		for _, footnoteLink := range ins.FootnoteLinks {
			for _, footnote := range footnoteLink.Footnotes {
				if footnote.ID == id {
					return &footnote
				}
			}
		}
	}
	return nil
}
