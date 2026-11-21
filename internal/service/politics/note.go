package politics

import (
	"auth-service/internal/model"
	"auth-service/internal/service"
	"auth-service/pkg/audit"
	"context"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// FilterNotes фильтрует входящий список айди заметок, возвращая только доступные пользователю и существующие в пространстве.
//
// Пример: список [1, 2, 3, 4, 5, 6], в пространстве только: [1, 2, 3], из них доступны пользователю: [2, 3] -> вернется только [2, 3].
func (s *Service) FilterNotes(ctx context.Context, req model.FilterNotesRequest) (map[uuid.UUID]model.NoteAccessInfo, error) {
	a := audit.Current(ctx, audit.OperationFilterNotes)
	if a == nil {
		return nil, audit.ErrMissingAttempt
	}

	a.At("filter_notes")
	a.Context(audit.EventContext{audit.KeySpaceID: req.SpaceID.String(), audit.KeyNoteIDs: req.NoteIDs})

	logrus.WithFields(logrus.Fields{
		"user_id":  req.UserID,
		"space_id": req.SpaceID,
		"note_ids": req.NoteIDs,
	}).Debug("filtering notes for space")

	spaceAccess, err := s.spaceAccessChecker.CheckSpaceAccess(ctx, req.UserID, req.SpaceID)
	if err != nil {
		a.NoteCancellation(err)
		a.Fail(audit.ErrCodeServiceUnavailable, audit.KindInfra, audit.ErrLevelWarn, "Could not check space membership", nil)

		return nil, err
	}

	if !spaceAccess.IsMember {
		logrus.WithFields(logrus.Fields{
			"user_id":  req.UserID,
			"space_id": req.SpaceID,
			"note_ids": req.NoteIDs,
		}).Debugf("user is not member: access denied")

		a.Fail(audit.ErrCodePermDeniedSpace, audit.KindDomain, audit.ErrLevelWarn, "User is not a member of the space", service.ErrUserNotMember)

		return map[uuid.UUID]model.NoteAccessInfo{}, service.ErrUserNotMember
	}

	existingIDs, err := s.storage.FilterNoteIDs(ctx, req.SpaceID, req.NoteIDs)
	if err != nil {
		a.NoteCancellation(err)
		a.Fail(audit.ErrCodeServiceUnavailable, audit.KindInfra, audit.ErrLevelWarn, "Could not look up notes in space", nil)

		return nil, err
	}

	notes, err := s.notePermissionResolver.ResolveNotePermissions(ctx, spaceAccess, existingIDs)
	if err != nil {
		a.NoteCancellation(err)
		a.Fail(audit.ErrCodeServiceUnavailable, audit.KindInfra, audit.ErrLevelWarn, "Could not resolve note permissions", nil)

		return nil, err
	}

	return notes, nil
}
