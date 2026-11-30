package hydratables

import (
	"encoding/xml"
	"log"
	"strings"
	"sync"

	"github.com/antchfx/xmlquery"
	"golang.org/x/net/html"
	"joshuanario.com/hyperfacts/pkg/attr"
	"joshuanario.com/hyperfacts/pkg/serializables"
)

type Document struct {
	Filename      string
	NamespaceMap  map[string]xml.Name
	ContextRefMap map[string]Context
}

func hydrateDocuments(folder *serializables.Folder, h *Hydratable) ([]*Document, []Instance, error) {
	if len(folder.Documents) <= 0 {
		return nil, nil, nil
	}
	docs := []*Document{}
	instances := []Instance{}
	for _, document := range folder.Documents {
		output, err := hydrateDocument(document, h)
		if err != nil {
			return nil, nil, err
		}
		docs = append(docs, output)
		inlineContexts := make([]Context, 0)
		for _, context := range output.ContextRefMap {
			inlineContexts = append(inlineContexts, context)
		}
		instances = append(instances, Instance{
			FileName: document.Filename,
			Contexts: inlineContexts,
		})
	}
	return docs, instances, nil
}

func hydrateDocument(source *serializables.Document, h *Hydratable) (*Document, error) {
	contextMap := hydrateDocumentContexts(source, h)
	np, err := attr.NewNameProvider(source.Html.Attr)
	if err != nil {
		return nil, err
	}
	nret := make(map[string]xml.Name)
	cret := make(map[string]Context)
	var lock1 sync.Mutex
	var goErr error
	var wg1 sync.WaitGroup
	wg1.Add(len(source.NonNumerics))
	for _, nnonNumeric := range source.NonNumerics {
		go func(nonNumeric *xmlquery.Node) {
			defer wg1.Done()
			if goErr != nil {
				return
			}
			name := attr.FindXpathAttr(nonNumeric.Attr, "name")
			contextRef := attr.FindXpathAttr(nonNumeric.Attr, "contextRef")
			xmlName, err := np.ProvideXmlName(name.Value)
			if err != nil {
				goErr = err
				return
			}
			context, found := contextMap[contextRef.Value]
			if !found {
				return
			}
			lock1.Lock()
			nret[name.Value] = *xmlName
			cret[contextRef.Value] = context
			lock1.Unlock()
		}(nnonNumeric)
	}
	wg1.Wait()
	if goErr != nil {
		return nil, goErr
	}
	var lock2 sync.Mutex
	var goErr2 error
	var wg2 sync.WaitGroup
	wg2.Add(len(source.NonFractions))
	for _, nnonFraction := range source.NonFractions {
		go func(nonFraction *xmlquery.Node) {
			defer wg2.Done()
			if goErr2 != nil {
				return
			}
			name := attr.FindXpathAttr(nonFraction.Attr, "name")
			contextRef := attr.FindXpathAttr(nonFraction.Attr, "contextRef")
			xmlName, err := np.ProvideXmlName(name.Value)
			if err != nil {
				goErr2 = err
				return
			}
			context, found := contextMap[contextRef.Value]
			if !found {
				return
			}
			lock2.Lock()
			nret[name.Value] = *xmlName
			cret[contextRef.Value] = context
			lock2.Unlock()
		}(nnonFraction)
	}
	wg2.Wait()
	if goErr2 != nil {
		return nil, goErr2
	}
	return &Document{
		Filename:      source.Filename,
		NamespaceMap:  nret,
		ContextRefMap: cret,
	}, nil
}

func hydrateDocumentContexts(source *serializables.Document, h *Hydratable) map[string]Context {
	rawHTML := source.Html.OutputXML(true)
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		log.Fatal(err)
	}
	htmlAttrs := make([]xml.Attr, 0)
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode {
			if n.Data == "html" {
				for _, attr := range n.Attr {
					space := ""
					local := attr.Key
					splits := strings.SplitN(attr.Key, ":", 2)
					if len(splits) == 2 {
						space = splits[0]
						local = splits[1]
					}
					htmlAttrs = append(htmlAttrs, xml.Attr{
						Name: xml.Name{
							Space: space,
							Local: local,
						},
						Value: attr.Val,
					})
				}
			}
		}
	}
	ret := make(map[string]Context)
	for _, node := range source.Contexts {
		if node.NamespaceURI != attr.XBRLI {
			continue
		}
		var context serializables.Context
		err := xml.Unmarshal([]byte(node.OutputXML(true)), &context)
		if err != nil {
			continue
		}
		item := Context{}
		idAttr := attr.FindAttr(context.XMLAttrs, "id")
		if idAttr == nil || idAttr.Value == "" {
			continue
		}
		item.ID = idAttr.Value
		newEntity := Entity{}
		entity := context.Entity[0]
		if len(entity.Identifier) <= 0 {
			continue
		}
		if entity.Identifier[0].CharData == "" {
			continue
		}
		schemeAttr := attr.FindAttr(entity.Identifier[0].XMLAttrs, "scheme")
		if schemeAttr == nil {
			continue
		}
		newEntity.Identifier.CharData = entity.Identifier[0].CharData
		newEntity.Identifier.Scheme = schemeAttr.Value
		if len(entity.Segment) > 0 {
			segment := DimensionContext{}
			if len(entity.Segment[0].ExplicitMember) > 0 {
				segment.ExplicitMembers = make([]ExplicitMember, 0, len(entity.Segment[0].ExplicitMember))
				for _, explicitMember := range entity.Segment[0].ExplicitMember {
					dimAttr := attr.FindAttr(explicitMember.XMLAttrs, "dimension")
					if dimAttr == nil {
						continue
					}
					dimName := attr.Xmlns(htmlAttrs, dimAttr.Value)
					if dimName.Space == "" {
						continue
					}
					dimRef, dimConcept, err := h.NameQuery(dimName.Space, dimName.Local)
					if err != nil || dimRef == "" || dimConcept == nil {
						continue
					}
					memName := attr.Xmlns(htmlAttrs, explicitMember.CharData)
					if memName.Space == "" {
						continue
					}
					memRef, memConcept, err := h.NameQuery(memName.Space, memName.Local)
					if err != nil || memRef == "" || memConcept == nil {
						continue
					}
					newExplicitMember := ExplicitMember{
						Dimension: struct {
							Href  string
							Value string
						}{
							Href:  dimRef,
							Value: dimAttr.Value,
						},
						Member: struct {
							Href     string
							CharData string
						}{
							Href:     memRef,
							CharData: explicitMember.CharData,
						},
					}
					segment.ExplicitMembers = append(segment.ExplicitMembers, newExplicitMember)
				}
			}
			if len(entity.Segment[0].TypedMember) > 0 {
				segment.TypedMembers = make([]TypedMember, 0, len(entity.Segment[0].TypedMember))
				for _, typedMember := range entity.Segment[0].TypedMember {
					dimAttr := attr.FindAttr(typedMember.XMLAttrs, "dimension")
					if dimAttr == nil {
						continue
					}
					dimName := attr.Xmlns(htmlAttrs, dimAttr.Value)
					if dimName.Space == "" {
						continue
					}
					dimRef, dimConcept, err := h.NameQuery(dimName.Space, dimName.Local)
					if err != nil || dimRef == "" || dimConcept == nil {
						continue
					}
					typedMembersMap, typedDomainArcs := hydrateTypedMembers(dimRef, typedMember.XMLInner,
						htmlAttrs, h)
					newTypedMember := TypedMember{
						Dimension: struct {
							Href            string
							Value           string
							TypedDomainHref string
						}{
							Href:            dimRef,
							TypedDomainHref: dimConcept.TypedDomainHref,
							Value:           dimAttr.Value,
						},
						TypedMembersMap: typedMembersMap,
						TypedDomainArcs: typedDomainArcs,
					}
					segment.TypedMembers = append(segment.TypedMembers, newTypedMember)
				}
			}
			newEntity.Segment = segment
		}
		item.Entity = newEntity
		if len(context.Period) > 0 {
			if len(context.Period[0].Instant) > 0 {
				instant := Instant{
					CharData: context.Period[0].Instant[0].CharData,
				}
				item.Period.Instant = instant
			}
			if len(context.Period[0].StartDate) > 0 && len(context.Period[0].EndDate) > 0 {
				duration := Duration{
					StartDate: context.Period[0].StartDate[0].CharData,
					EndDate:   context.Period[0].EndDate[0].CharData,
				}
				item.Period.Duration = duration
			}
		}
		if len(context.Scenario) > 0 {
			scenario := DimensionContext{}
			if len(context.Scenario[0].ExplicitMember) > 0 {
				scenario.ExplicitMembers = make([]ExplicitMember, 0, len(context.Scenario[0].ExplicitMember))
				for _, explicitMember := range context.Scenario[0].ExplicitMember {
					dimAttr := attr.FindAttr(explicitMember.XMLAttrs, "dimension")
					if dimAttr == nil || dimAttr.Value == "" {
						continue
					}
					dimName := attr.Xmlns(htmlAttrs, dimAttr.Value)
					if dimName.Space == "" {
						continue
					}
					dimRef, dimConcept, err := h.NameQuery(dimName.Space, dimName.Local)
					if err != nil || dimRef == "" || dimConcept == nil {
						continue
					}
					memName := attr.Xmlns(htmlAttrs, explicitMember.CharData)
					if memName.Space == "" {
						continue
					}
					memRef, memConcept, err := h.NameQuery(memName.Space, memName.Local)
					if err != nil || memRef == "" || memConcept == nil {
						continue
					}
					newExplicitMember := ExplicitMember{
						Dimension: struct {
							Href  string
							Value string
						}{
							Href:  dimRef,
							Value: dimAttr.Value,
						},
						Member: struct {
							Href     string
							CharData string
						}{
							Href:     memRef,
							CharData: explicitMember.CharData,
						},
					}
					scenario.ExplicitMembers = append(scenario.ExplicitMembers, newExplicitMember)
				}
			}
			if len(context.Scenario[0].TypedMember) > 0 {
				scenario.TypedMembers = make([]TypedMember, 0, len(context.Scenario[0].TypedMember))
				for _, typedMember := range context.Scenario[0].TypedMember {
					dimAttr := attr.FindAttr(typedMember.XMLAttrs, "dimension")
					if dimAttr == nil || dimAttr.Value == "" {
						continue
					}
					dimName := attr.Xmlns(htmlAttrs, dimAttr.Value)
					if dimName.Space == "" {
						continue
					}
					dimRef, dimConcept, err := h.NameQuery(dimName.Space, dimName.Local)
					if err != nil || dimRef == "" || dimConcept == nil {
						continue
					}
					typedMembersMap, typedDomainArcs := hydrateTypedMembers(dimRef, typedMember.XMLInner,
						htmlAttrs, h)
					newTypedMember := TypedMember{
						Dimension: struct {
							Href            string
							Value           string
							TypedDomainHref string
						}{
							Href:            dimRef,
							Value:           dimAttr.Value,
							TypedDomainHref: dimConcept.TypedDomainHref,
						},
						TypedMembersMap: typedMembersMap,
						TypedDomainArcs: typedDomainArcs,
					}
					scenario.TypedMembers = append(scenario.TypedMembers, newTypedMember)
				}
			}
			item.Scenario = scenario
		}
		ret[item.ID] = item
	}
	return ret
}
