package catalog

const (
	AlreadyLiked      Code = "already-liked"
	NotLiked          Code = "not-liked"
	CoinLimit         Code = "coin-limit"
	InsufficientCoins Code = "insufficient-coins"
	OwnVideo          Code = "own-video"
	AlreadyTripled    Code = "already-tripled"
)

// A missing public count is distinct from a verified zero.
type Count struct {
	Value int64
	Known bool
}

type EngagementStats struct {
	Likes, Coins, Favorites Count
}

type Relation struct {
	Liked, Favorite bool
	Coins           int
}

func (r Relation) Tripled() bool { return r.Liked && r.Favorite && r.Coins > 0 }

type EngagementAction uint8

const (
	Like EngagementAction = iota + 1
	Unlike
	Coin
	Triple
)

type EngagementChange struct {
	Action     EngagementAction
	Coins      int
	SelectLike bool
}

func (change EngagementChange) Validate() error {
	switch change.Action {
	case Like, Unlike, Triple:
		if change.Coins == 0 && !change.SelectLike {
			return nil
		}
	case Coin:
		if change.Coins == 1 || change.Coins == 2 {
			return nil
		}
	}
	return Invalid
}

// The triple receipt describes individual outcomes, not current membership.
type TripleReceipt struct {
	Liked, Coined, Favorited bool
	Coins                    int
}
