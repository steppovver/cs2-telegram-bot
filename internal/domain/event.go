package domain

type EventKind int

const (
	EventNew EventKind = iota
	EventStarted
	EventOpponent
	EventTimeChanged
)

type MatchEvent struct {
	Match       Match
	Kind        EventKind
	TimeChanged bool
	// FavA/FavB — какая сторона любимая у получателя этой копии события.
	FavA bool
	FavB bool
}
