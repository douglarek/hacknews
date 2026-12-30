package app

import (
	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	storyVoteButtonStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(36),
		s.Height(36),
		s.Padding(0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(18),
		s.Background(s.Transparent),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
	commentActionRowStyle = s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(2),
		s.PaddingTop(4),
	)
	commentActionButtonStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(5),
		s.Padding(4, 8),
		s.MinHeight(32),
		s.Radius(8),
		s.Background(s.Transparent),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
)

// voteShown and favoriteShown say whether an action is available for an
// item. Before the item page has been read the answer is yes, so the
// controls do not pop in later; once the page shows no link for the item
// (the reader's own submission, for example), it hides.
func (d *storyDetail) voteShown(itemID int, author string) func() bool {
	return func() bool {
		state := d.app.account.state.Get()
		if !activitySignedIn(state) {
			return false
		}
		if author != "" && author == state.username {
			// Hacker News does not offer a vote on the reader's own item.
			return false
		}
		if actions, ok := d.actions.states.Get()[itemID]; ok {
			return actions.HasVote()
		}
		return true
	}
}

func (d *storyDetail) favoriteShown(itemID int) func() bool {
	return func() bool {
		if !activitySignedIn(d.app.account.state.Get()) {
			return false
		}
		if state, ok := d.actions.states.Get()[itemID]; ok {
			if state.FavoriteKnown {
				return state.HasFavorite()
			}
			// A comment's favorite link is on its own page; the story
			// page only told us it has none there. Keep the control and
			// let the action ask for that page when tapped.
			return true
		}
		return true
	}
}

func (d *storyDetail) storyVoteButton(story hn.Item, c *ui.Context) ui.Element {
	voted := func() bool { return d.actions.states.Get()[story.ID].Voted() }
	pending := func() bool { return d.actions.pendingFor(story.ID, itemActionVote) }
	label := func() string {
		if voted() {
			return locales.ActionUnvoteStory()
		}
		return locales.ActionUpvoteStory()
	}
	btn := ui.ButtonBase().
		Label(label).
		Tooltip(label).
		Style(storyVoteButtonStyle).
		Disabled(pending).
		OnClick(func() { d.actions.ToggleVote(c, story.ID) })
	btn.Children(func() {
		ui.Show(pending, func() {
			ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Icon(iconVoteUp).Style(
				s.Width(20),
				s.Height(20),
				s.Dynamic(func() s.Attr {
					if voted() {
						return s.TextColor(brandSolid)
					}
					return s.TextColor(s.Palette.TextMuted)
				}),
			)
		})
	})
	return btn
}

func (d *storyDetail) storyFavoriteButton(story hn.Item, c *ui.Context) ui.Element {
	favorited := func() bool { return d.actions.states.Get()[story.ID].Favorited() }
	pending := func() bool { return d.actions.pendingFor(story.ID, itemActionFavorite) }
	label := func() string {
		if favorited() {
			return locales.ActionUnfavoriteStory()
		}
		return locales.ActionFavoriteStory()
	}
	btn := ui.ButtonBase().
		Label(label).
		Tooltip(label).
		Style(storyIconButtonStyle).
		Disabled(pending).
		OnClick(func() { d.actions.ToggleFavorite(c, story.ID) })
	btn.Children(func() {
		ui.Show(pending, func() {
			ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Icon(iconStar).Style(
				s.Width(20),
				s.Height(20),
				s.Dynamic(func() s.Attr {
					if favorited() {
						return s.TextColor(brandSolid)
					}
					return s.TextColor(s.Palette.TextMuted)
				}),
			)
		})
	})
	return btn
}

// commentActionRow puts the vote and favorite controls under a comment's
// body, where Hacker News puts its reply link, so the comment header keeps
// its existing set of icons.
func (d *storyDetail) commentActionRow(n *commentNode) {
	c := ui.Current()
	ui.Show(func() bool {
		return activitySignedIn(d.app.account.state.Get()) &&
			!n.item.Deleted && !n.item.Dead && commentHasAuthor(n.item)
	}, func() {
		ui.Row().Style(commentActionRowStyle).Children(func() {
			ui.Show(d.voteShown(n.id, n.item.By), func() {
				d.commentVoteButton(n, c)
			})
			ui.Show(d.favoriteShown(n.id), func() {
				d.commentFavoriteButton(n, c)
			})
		})
	})
}

func (d *storyDetail) commentVoteButton(n *commentNode, c *ui.Context) ui.Element {
	author := commentAuthor(n.item)
	voted := func() bool { return d.actions.states.Get()[n.id].Voted() }
	pending := func() bool { return d.actions.pendingFor(n.id, itemActionVote) }
	label := func() string {
		if voted() {
			return locales.ActionUnvoteComment(author)
		}
		return locales.ActionUpvoteComment(author)
	}
	visible := func() string {
		if voted() {
			return locales.ActionUnvote()
		}
		return locales.ActionUpvote()
	}
	btn := ui.ButtonBase().
		Label(label).
		Style(commentActionButtonStyle).
		Disabled(pending).
		OnClick(func() { d.actions.ToggleVote(c, n.id) })
	btn.Children(func() {
		ui.Show(pending, func() {
			ui.Spinner().Style(s.Width(15), s.Height(15))
		}, func() {
			ui.Icon(iconVoteUp).Style(
				s.Width(17),
				s.Height(17),
				s.Dynamic(func() s.Attr {
					if voted() {
						return s.TextColor(brandSolid)
					}
					return s.TextColor(s.Palette.TextMuted)
				}),
			)
		})
		ui.Text(visible).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Medium),
			s.Dynamic(func() s.Attr {
				if voted() {
					return s.TextColor(brand)
				}
				return s.TextColor(s.Palette.TextMuted)
			}),
		)
	})
	return btn
}

func (d *storyDetail) commentFavoriteButton(n *commentNode, c *ui.Context) ui.Element {
	author := commentAuthor(n.item)
	favorited := func() bool { return d.actions.states.Get()[n.id].Favorited() }
	pending := func() bool { return d.actions.pendingFor(n.id, itemActionFavorite) }
	label := func() string {
		if favorited() {
			return locales.ActionUnfavoriteComment(author)
		}
		return locales.ActionFavoriteComment(author)
	}
	visible := func() string {
		if favorited() {
			return locales.ActionUnfavorite()
		}
		return locales.ActionFavorite()
	}
	btn := ui.ButtonBase().
		Label(label).
		Style(commentActionButtonStyle).
		Disabled(pending).
		OnClick(func() { d.actions.ToggleFavorite(c, n.id) })
	btn.Children(func() {
		ui.Show(pending, func() {
			ui.Spinner().Style(s.Width(15), s.Height(15))
		}, func() {
			ui.Icon(iconStar).Style(
				s.Width(17),
				s.Height(17),
				s.Dynamic(func() s.Attr {
					if favorited() {
						return s.TextColor(brandSolid)
					}
					return s.TextColor(s.Palette.TextMuted)
				}),
			)
		})
		ui.Text(visible).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Medium),
			s.Dynamic(func() s.Attr {
				if favorited() {
					return s.TextColor(brand)
				}
				return s.TextColor(s.Palette.TextMuted)
			}),
		)
	})
	return btn
}
