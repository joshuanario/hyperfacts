package renderables

import (
	"encoding/json"
	"slices"

	"joshuanario.com/hyperfacts/pkg/hydratables"
)

type Expressable struct {
	Href    string
	Labels  LabelPack
	Context struct {
		Period LanguagePack
		VoidQuadrant
		ContextualMemberGrid
	}
	Expression *MultilingualFact
	Footnotes  []string
}

func MarshalExpressable(documentName, name string, contextref string, h *hydratables.Hydratable) ([]byte, error) {
	index := slices.IndexFunc(h.Documents, func(d *hydratables.Document) bool {
		return d.Filename == documentName
	})
	if index < 0 {
		return nil, nil
	}
	document := h.Documents[index]
	xmlname, found := document.NamespaceMap[name]
	if !found {
		return nil, nil
	}
	extractedContext, found := document.ContextRefMap[contextref]
	if !found {
		return nil, nil
	}
	href, _, err := h.NameQuery(xmlname.Space, xmlname.Local)
	if err != nil {
		return nil, err
	}
	labels := GetLabel(h, href)

	hydratedFact := h.FindEquivalentFact(href, extractedContext)
	if hydratedFact == nil {
		return nil, nil
	}
	period := periodMultilingualString(labels, &extractedContext)
	entity := stringify(&Entity{
		Scheme:   extractedContext.Entity.Identifier.Scheme,
		CharData: extractedContext.Entity.Identifier.CharData,
	})
	relevantContexts, segment, scenario, _ := getRelevantContexts(entity, h, []string{
		href,
	})
	expressedContexts := make([]relevantContext, 0)
	for _, relevantContext := range relevantContexts {
		if relevantContext.ContextRef == contextref {
			expressedContexts = append(expressedContexts, relevantContext)
			break
		}
	}
	memberGrid, voidQuadrant := getMemberGridAndVoidQuadrant(expressedContexts, segment, scenario)
	footnotes := h.GetFootnotes(hydratedFact)
	footnoteTexts := make([]string, 0, len(footnotes))
	for _, footnote := range footnotes {
		footnoteTexts = append(footnoteTexts, footnote.InnerHtml)
	}
	return json.Marshal(Expressable{
		Href:   href,
		Labels: labels,
		Context: struct {
			Period LanguagePack
			VoidQuadrant
			ContextualMemberGrid
		}{
			Period:               period,
			VoidQuadrant:         voidQuadrant,
			ContextualMemberGrid: memberGrid,
		},
		Expression: render(hydratedFact, h, h, []Lang{PureLabel}),
		Footnotes:  footnoteTexts,
	})
}
