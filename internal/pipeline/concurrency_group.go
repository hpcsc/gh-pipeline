package pipeline

import "strings"

type ConcurrencyGroup struct {
	Name    string
	Unknown string
}

func (g *ConcurrencyGroup) named() bool {
	return g != nil && g.Name != ""
}

func (g *ConcurrencyGroup) sameAs(other *ConcurrencyGroup) bool {
	return g.named() && other.named() && strings.EqualFold(g.Name, other.Name)
}
