package hydratables

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"joshuanario.com/hyperfacts/pkg/attr"
	"joshuanario.com/hyperfacts/pkg/serializables"
)

func convertToInstance(file *serializables.JsonFile, fileName string, h *Hydratable) (*Instance, error) {
	if len(fileName) <= 0 {
		return nil, fmt.Errorf("empty file name")
	}
	if file == nil {
		return nil, fmt.Errorf("empty file")
	}
	ret := Instance{}
	ret.FileName = fileName
	nsArray := make([]xml.Attr, 0)
	for prefix, ns := range file.Namespaces {
		nsArray = append(nsArray, xml.Attr{
			Name: xml.Name{
				Space: "xmlns",
				Local: prefix,
			},
			Value: ns,
		})
	}
	ret.Contexts = convertContexts(file, nsArray, h)
	ret.Units = convertUnits(file, nsArray)
	ret.Facts = convertFacts(file, nsArray, h)
	ret.FootnoteLinks = convertFootnoteLinks(file)
	return &ret, nil
}

// toXbrlDate converts an xBRL-JSON datetime to an XBRL XML date.
// For end dates and instants, a midnight time means "end of the previous day",
// so it subtracts one day. Values with a time other than midnight keep their full datetime.
func toXbrlDate(s string, isEnd bool) string {
	date, clock, hasTime := strings.Cut(s, "T")
	if !hasTime {
		return s
	}
	if clock != "00:00:00" {
		return s // real time component: keep the full datetime
	}
	if !isEnd {
		return date
	}
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, -1).Format("2006-01-02")
}

func convertContexts(jsonFile *serializables.JsonFile, nsArray []xml.Attr, h *Hydratable) []Context {
	ret := make([]Context, 0)
	for id, jFact := range jsonFile.Facts {
		item := Context{}
		item.ID = "$" + id
		entity := Entity{}
		splits := strings.SplitN(jFact.Dimensions[serializables.JsonEntity], ":", 2)
		entityPrefix := splits[0]
		var ns string
		found := false
		if ns, found = jsonFile.Namespaces[entityPrefix]; !found {
			return []Context{}
		}
		entity.Identifier.CharData = splits[1]
		entity.Identifier.Scheme = ns

		splits = strings.SplitN(jFact.Dimensions[serializables.JsonPeriod], "/", 2)
		if len(splits) == 1 {
			item.Period.Instant.CharData = toXbrlDate(splits[0], true)
		}
		if len(splits) == 2 {
			item.Period.Duration.StartDate = toXbrlDate(splits[0], false)
			item.Period.Duration.EndDate = toXbrlDate(splits[1], true)
		}

		skip := map[string]struct{}{serializables.JsonConcept: {}, serializables.JsonEntity: {}, serializables.JsonPeriod: {}, serializables.JsonUnit: {}, serializables.JsonLanguage: {}}
		members := make(map[string]string, len(jFact.Dimensions))
		for k, v := range jFact.Dimensions {
			if _, ok := skip[k]; !ok {
				members[k] = v
			}
		}
		if len(members) > 0 {
			segment := DimensionContext{}
			for dimension, member := range members {
				splits = strings.SplitN(dimension, ":", 2)
				if ns, found = jsonFile.Namespaces[splits[0]]; !found {
					return []Context{}
				}
				dimRef, dimConcept, err := h.NameQuery(ns, splits[1])
				if err != nil || dimRef == "" || dimConcept == nil {
					return []Context{}
				}

				splits = strings.SplitN(member, ":", 2)
				if len(splits) == 2 {
					if ns, found = jsonFile.Namespaces[splits[0]]; !found {
						return []Context{}
					}
					memRef, memConcept, err := h.NameQuery(ns, splits[1])
					if err != nil || memRef == "" || memConcept == nil {
						return []Context{}
					}
					newExplicitMember := ExplicitMember{
						Dimension: struct {
							Href  string
							Value string
						}{
							Href:  dimRef,
							Value: dimension,
						},
						Member: struct {
							Href     string
							CharData string
						}{
							Href:     memRef,
							CharData: member,
						},
					}
					segment.ExplicitMembers = append(segment.ExplicitMembers, newExplicitMember)
				} else {
					typedMembersMap, typedDomainArcs := convertTypedMember(dimRef, member,
						jsonFile, nsArray, h)
					if ns, found = jsonFile.Namespaces[splits[0]]; !found {
						return []Context{}
					}
					memRef, memConcept, err := h.NameQuery(ns, splits[1])
					if err != nil || memRef == "" || memConcept == nil {
						return []Context{}
					}
					newTypedMember := TypedMember{
						Dimension: struct {
							Href            string
							Value           string
							TypedDomainHref string
						}{
							Href:            dimRef,
							Value:           dimension,
							TypedDomainHref: dimConcept.TypedDomainHref,
						},
						TypedMembersMap: typedMembersMap,
						TypedDomainArcs: typedDomainArcs,
					}
					segment.TypedMembers = append(segment.TypedMembers, newTypedMember)
				}
			}
			entity.Segment = segment
		}
		item.Entity = entity
		ret = append(ret, item)
	}
	sort.SliceStable(ret, func(i int, j int) bool {
		return ret[i].ID < ret[j].ID
	})
	return ret
}

func convertTypedMember(dimensionHref string, typedMember string, jsonFile *serializables.JsonFile, nsArray []xml.Attr, h *Hydratable) (map[string]string, []TypedDomainArc) {
	retMap := make(map[string]string)
	arcs := make([]TypedDomainArc, 0)

	reader := bufio.NewReader(strings.NewReader(typedMember))
	d := xml.NewDecoder(reader)
	order := 0
	var stack Stack
	stack = make([]*Concept, 0)
	prevHref := dimensionHref
	_, prev, err := h.HashQuery(dimensionHref)
	dimension := prev
	if err != nil {
		return nil, nil
	}
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		switch token := token.(type) {
		case xml.StartElement:
			startElem := token
			startElemName := attr.Xmlns(nsArray, startElem.Name.Space+":"+startElem.Name.Local)
			if startElemName.Space == "" {
				continue
			}
			currHref, curr, err := h.NameQuery(startElemName.Space, startElemName.Local)
			if err != nil {
				return nil, nil
			}
			order++
			stack.Push(curr)
			arcs = append(arcs, TypedDomainArc{
				From:  prevHref,
				To:    currHref,
				Order: float64(order),
			})
			prev = curr
			prevHref = currHref
		case xml.EndElement:
			endElem := token
			popped, ok := stack.Pop()
			if !ok {
				return nil, nil
			}
			endElemName := attr.Xmlns(nsArray, endElem.Name.Space+":"+endElem.Name.Local)
			if (popped.XMLName.Local != endElemName.Local) && (popped.XMLName.Space != endElemName.Space) {
				return nil, nil
			}
			prev, ok = stack.Pop()
			if ok {
				stack.Push(prev)
			} else {
				prev = dimension
			}
		case xml.CharData:
			charData := token
			str := strings.TrimSpace(string(charData))
			if str == "" {
				continue
			}
			typedDomainHref, _, err := h.NameQuery(prev.XMLName.Space, prev.XMLName.Local)
			if err != nil {
				return nil, nil
			}
			retMap[typedDomainHref] = str
		}
	}

	return retMap, arcs
}

func convertUnits(jsonFile *serializables.JsonFile, nsArray []xml.Attr) []Unit {
	ret := make([]Unit, 0)
	for factId, fact := range jsonFile.Facts {
		var unitRef string
		found := false
		if unitRef, found = fact.Dimensions[serializables.JsonUnit]; !found {
			continue
		}
		item := Unit{}
		splits := strings.SplitN(unitRef, "/", 2)
		if len(splits) == 2 {
			numeratorPrefixedName := splits[0]
			numeratorMeasure := UnitMeasure{
				XMLName:  attr.Xmlns(nsArray, numeratorPrefixedName),
				CharData: numeratorPrefixedName,
			}
			denominatorPrefixedName := splits[1]
			denominatorMeasure := UnitMeasure{
				XMLName:  attr.Xmlns(nsArray, denominatorPrefixedName),
				CharData: denominatorPrefixedName,
			}
			divide := UnitDivide{
				UnitNumerator: struct{ Measure UnitMeasure }{
					Measure: numeratorMeasure,
				},
				UnitDenominator: struct{ Measure UnitMeasure }{
					Measure: denominatorMeasure,
				},
			}
			item.Divide = divide
		}
		if len(splits) > 0 {
			itemPrefixedName := splits[0]
			item.Measure = UnitMeasure{
				XMLName:  attr.Xmlns(nsArray, itemPrefixedName),
				CharData: itemPrefixedName,
			}
		}

		item.ID = "$" + factId
		ret = append(ret, item)
	}

	return ret
}

func convertFacts(jsonFile *serializables.JsonFile, nsArray []xml.Attr, h *Hydratable) []Fact {
	ret := make([]Fact, 0, len(jsonFile.Facts))
	for factId, fact := range jsonFile.Facts {
		if _, found := fact.Dimensions[serializables.JsonFootnoteId]; found {
			continue
		}
		idVal := factId
		concept := fact.Dimensions[serializables.JsonConcept]
		splits := strings.SplitN(concept, ":", 2)
		if len(splits) != 2 {
			continue
		}
		ns := attr.Ns(nsArray, splits[0])
		factRef, factConcept, err := h.NameQuery(ns, splits[1])
		if err != nil || factRef == "" || factConcept == nil {
			continue
		}
		contextRef := "$" + factId
		unitRef := "$" + factId
		precisionVal := Precisionless
		decimal := fact.Decimals
		if decimal != nil {
			precisionVal = Precision(*decimal)
		} else {
			isNumeric := IsNumeric(*factConcept)
			if isNumeric {
				precisionVal = Exact //if nil, this is exact
			}
		}
		nilVal := fact.Value == nil
		factValue := ""
		if !nilVal {
			factValue = *fact.Value
		}
		newFact := Fact{
			ID:         idVal,
			Href:       factRef,
			ContextRef: contextRef,
			UnitRef:    unitRef,
			Precision:  precisionVal,
			IsNil:      nilVal,
			XMLInner:   factValue,
		}
		ret = append(ret, newFact)
	}
	sort.SliceStable(ret, func(i int, j int) bool {
		return ret[i].ID < ret[j].ID
	})
	return ret
}

func convertFootnoteLinks(jsonFile *serializables.JsonFile) []FootnoteLink {
	ret := make([]FootnoteLink, 1)
	ret[0] = FootnoteLink{}
	for factId, fact := range jsonFile.Facts {
		if len(fact.Links.Footnote) > 0 || len(fact.Links.Footnote[serializables.JsonLinkKey]) > 0 {
			newLoc := FootnoteLinkLoc{
				Href:  "$" + factId,
				Label: factId,
			}
			ret[0].Locs = append(ret[0].Locs, newLoc)
			for _, footnoteId := range fact.Links.Footnote[serializables.JsonLinkKey] {
				ret[0].FootnoteArcs = make([]FootnoteArc, 0)
				newFootnoteArc := FootnoteArc{
					Arcrole: attr.FactFootnoteArcrole,
					From:    factId,
					To:      footnoteId,
				}
				ret[0].FootnoteArcs = append(ret[0].FootnoteArcs, newFootnoteArc)
			}
			continue
		}
		if fact.Value == nil {
			continue
		}
		if noteId, found := fact.Dimensions[serializables.JsonFootnoteId]; found {
			var lang string
			if lang, found := fact.Dimensions[serializables.JsonLanguage]; found {
				if lang == "" {
					continue
				}
			} else {
				continue
			}
			ret[0].Footnotes = make([]Footnote, 0)
			newFootnote := Footnote{
				ID:        noteId,
				Label:     noteId,
				Lang:      lang,
				InnerHtml: *fact.Value,
			}
			ret[0].Footnotes = append(ret[0].Footnotes, newFootnote)
		}
	}
	return ret
}
