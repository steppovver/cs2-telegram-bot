package domain

type CatalogTeam struct {
	ID      int64           `json:"id"`
	Name    string          `json:"name"`
	Players []CatalogPlayer `json:"players"`
}

type CatalogPlayer struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
