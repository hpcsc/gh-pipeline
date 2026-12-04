package view

import (
	"net/url"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type chosenRows struct {
	pageAddress    string
	listedRowName  string
	firstRowName   string
	secondRowName  string
	historyRowName string
}

func chosenRowsOf(pageAddress string, query url.Values) chosenRows {
	return chosenRows{pageAddress: pageAddress, listedRowName: query.Get("behind"), firstRowName: query.Get("first"), secondRowName: query.Get("second"), historyRowName: query.Get("history")}
}

func (c chosenRows) opensList() bool {
	return c.listedRowName != ""
}

func (c chosenRows) comparesRows() bool {
	return c.firstRowName != "" || c.secondRowName != ""
}

func (c chosenRows) namesTwoRows() bool {
	return c.firstRowName != "" && c.secondRowName != "" && c.firstRowName != c.secondRowName
}

func (c chosenRows) opensHistory() bool {
	return c.historyRowName != ""
}

func (c chosenRows) listedLiveOf(environments []pipeline.Environment) *pipeline.Deployment {
	return c.liveOf(environments, c.listedRowName)
}

func (c chosenRows) comparedLivesOf(environments []pipeline.Environment) (first, second *pipeline.Deployment) {
	return c.liveOf(environments, c.firstRowName), c.liveOf(environments, c.secondRowName)
}

func (c chosenRows) historyRowOf(environments []pipeline.Environment) (pipeline.Environment, bool) {
	return c.rowOf(environments, c.historyRowName)
}

func (c chosenRows) liveOf(environments []pipeline.Environment, rowName string) *pipeline.Deployment {
	environment, _ := c.rowOf(environments, rowName)
	return environment.Live
}

func (c chosenRows) rowOf(environments []pipeline.Environment, rowName string) (pipeline.Environment, bool) {
	for _, environment := range environments {
		if environment.NameWithMatrixValues() == rowName {
			return environment, true
		}
	}
	return pipeline.Environment{}, false
}

func (c chosenRows) query() string {
	values := url.Values{}
	for key, rowName := range map[string]string{"behind": c.listedRowName, "first": c.firstRowName, "second": c.secondRowName, "history": c.historyRowName} {
		if rowName != "" {
			values.Set(key, rowName)
		}
	}
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}

func (c chosenRows) address() string {
	return c.pageAddress + c.query()
}

func (c chosenRows) listAddressOf(rowName string) string {
	c.listedRowName = rowName
	return c.address()
}

func (c chosenRows) addressWithNoList() string {
	c.listedRowName = ""
	return c.address()
}

func (c chosenRows) addressWithNoComparison() string {
	c.firstRowName, c.secondRowName = "", ""
	return c.address()
}

func (c chosenRows) historyAddressOf(rowName string) string {
	c.historyRowName = rowName
	return c.address()
}

func (c chosenRows) addressWithNoHistory() string {
	c.historyRowName = ""
	return c.address()
}
