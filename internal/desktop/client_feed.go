package desktop

import (
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/video"
)

func (v *Client) SetRecommendations(cards []catalog.Summary, covers video.Images, open func(catalog.Entry) error) {
	first := v.landing() == catalogTab
	v.feed.SetCards(cards, covers, open)
	if v.tab == catalogTab && first && v.feed.Available() {
		v.show(feedTab)
	}
	if v.tab == feedTab && !v.feed.Available() {
		v.show(catalogTab)
	}
	if v.accountOrigin == feedTab && !v.feed.Available() {
		v.accountOrigin = catalogTab
	}
}

// SetRecommendationFeed accepts only presentation state. Controls capture both
// revisions; composition rechecks them and route eligibility before admission.
func (v *Client) SetRecommendationFeed(scope uint64, state catalog.RecommendationState, eligible bool, notice string,
	covers video.Images, open func(catalog.Entry) error, refresh, retry, more func(uint64, uint64) error) {
	first := !v.feed.Available()
	v.feed.Update(scope, state, eligible, notice, covers, open, refresh, retry, more)
	if first && v.tab == catalogTab {
		v.show(feedTab)
	}
}

func (v *Client) RecommendationsVisible() bool { return v.tab == feedTab && v.feed.Available() }

func (v *Client) ShowRecommendations() {
	if v.feed.Available() {
		v.browse(feedTab)
	}
}

func (v *Client) VisibleCoverIDs() []string {
	switch v.tab {
	case feedTab:
		return v.feed.VisibleCoverIDs()
	case liveTab:
		return v.live.VisibleCoverIDs()
	case creatorTab:
		return v.creator.view.VisibleCoverIDs()
	case followingTab, cloudTab, laterTab, favoritesTab:
		if v.LibrarySection() == v.library.State().Section {
			return v.library.VisibleCoverIDs()
		}
	case playerTab:
		if v.PlayerVisible() {
			return v.player.VisibleCoverIDs()
		}
	case catalogTab:
		if v.Catalog != nil {
			return v.Catalog.VisibleCoverIDs()
		}
	}
	return nil
}

// NearbyCoverIDs returns at most the next row in the current grid.
func (v *Client) NearbyCoverIDs() []string {
	switch v.tab {
	case feedTab:
		return v.feed.NearbyCoverIDs()
	case liveTab:
		return v.live.NearbyCoverIDs()
	case creatorTab:
		return v.creator.view.NearbyCoverIDs()
	case followingTab, cloudTab, laterTab, favoritesTab:
		if v.LibrarySection() == v.library.State().Section {
			return v.library.NearbyCoverIDs()
		}
	}
	return nil
}
