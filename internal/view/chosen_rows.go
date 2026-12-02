package view

import "net/url"

type chosenRows struct {
	pageAddress   string
	listedRowName string
}

func (c chosenRows) namesBehind() bool {
	return c.listedRowName != ""
}

func (c chosenRows) query() string {
	if !c.namesBehind() {
		return ""
	}
	return "?" + url.Values{"behind": {c.listedRowName}}.Encode()
}

func (c chosenRows) behindAddressOf(rowName string) string {
	return c.pageAddress + "?" + url.Values{"behind": {rowName}}.Encode()
}

func (c chosenRows) addressWithNoList() string {
	return c.pageAddress
}
