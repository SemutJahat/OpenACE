package server

import (
	"context"
	"errors"

	"openace/internal/catalog"
	"openace/internal/store"
)

// The schedule blockers reuse the checks of startTitleVideo. An error is an
// internal failure; an empty message means nothing blocks.

// scheduleGlobalBlock is what stops every plan: the team is gone or the
// ElevenLabs key is missing.
func (s *Server) scheduleGlobalBlock(ctx context.Context) (string, error) {
	if lib := s.cfg.Library; lib != nil {
		if _, err := lib.Team(ctx, catalog.TitleVideoTeam); errors.Is(err, catalog.ErrNotFound) {
			return "team " + catalog.TitleVideoTeam + " tidak ada; jalankan ulang OpenACE untuk memulihkannya", nil
		} else if err != nil {
			return "", err
		}
	}
	if _, err := s.Credential(ctx, "elevenlabs"); errors.Is(err, ErrNoCredential) {
		return errTitleVideoKey, nil
	} else if err != nil {
		return "", err
	}
	return "", nil
}

// schedulePlanBlock is what stops one plan: its persona, voice or role
// profiles. A missing team is the global blocker, so it gives "" here.
func (s *Server) schedulePlanBlock(ctx context.Context, p store.ContentPlan) (string, error) {
	persona, err := s.cfg.Store.GetPersona(ctx, p.PersonaID)
	if errors.Is(err, store.ErrNotFound) {
		return errNoPersona, nil
	} else if err != nil {
		return "", err
	}
	if _, msg, err := s.resolveTitleVideoVoice(ctx, persona); err != nil || msg != "" {
		return msg, err
	}
	if s.cfg.Library == nil {
		return "", nil
	}
	tpl, err := s.cfg.Library.Team(ctx, catalog.TitleVideoTeam)
	if errors.Is(err, catalog.ErrNotFound) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	_, msg, err := s.resolveTitleVideoRoles(ctx, tpl, p.Roles)
	return msg, err
}

// itemBlockMsg is what stops an item, given whether its copywriting or visual
// style is gone. The scheduler and the API both use it.
func itemBlockMsg(copywritingMissing, visualStyleMissing bool) string {
	switch {
	case copywritingMissing:
		return errNoCopywriting
	case visualStyleMissing:
		return errNoVisualStyle
	}
	return ""
}

// scheduleItemBlock is what stops one item: its copywriting or visual style.
func (s *Server) scheduleItemBlock(ctx context.Context, it store.PlanItem) (string, error) {
	st := s.cfg.Store
	_, cwErr := st.GetCopywriting(ctx, it.CopywritingID)
	if cwErr != nil && !errors.Is(cwErr, store.ErrNotFound) {
		return "", cwErr
	}
	_, vsErr := st.GetVisualStyle(ctx, it.VisualStyleID)
	if vsErr != nil && !errors.Is(vsErr, store.ErrNotFound) {
		return "", vsErr
	}
	return itemBlockMsg(cwErr != nil, vsErr != nil), nil
}
