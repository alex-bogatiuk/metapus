package security_profile

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

// ProgramCache holds compiled rule expressions; security.PolicyEngine is one.
type ProgramCache interface {
	InvalidateCache(ruleID string)
}

// Journal keeps the history of profile changes.
type Journal interface {
	eventlog.Writer
	eventlog.ChangeReader
}

// ServiceDeps are the dependencies of Service. Provider and Programs may be
// nil: then there is no cache to clear.
type ServiceDeps struct {
	Profiles Repository
	Rules    PolicyRuleRepository
	Tx       tx.Manager
	Journal  Journal
	Fields   FieldVocabulary
	Provider ProfileProvider
	Programs ProgramCache
}

// Service changes security profiles, their rules and their users. Each change
// runs in one transaction with its record in the event log: it locks the
// profile before reading what it compares, and a record that cannot be written
// undoes the change. A command that changes nothing leaves no record. Caches
// are cleared after the commit.
//
// Lock order: the user, then the profile, then the assignments.
type Service struct {
	ServiceDeps
}

// NewService creates the service.
func NewService(deps ServiceDeps) *Service {
	return &Service{ServiceDeps: deps}
}

// Create saves a new profile and returns it as stored.
func (s *Service) Create(ctx context.Context, profile *SecurityProfile) (*SecurityProfile, error) {
	if err := s.validate(ctx, profile); err != nil {
		return nil, err
	}
	return s.create(ctx, func(context.Context) (*SecurityProfile, []*PolicyRule, error) {
		return profile, nil, nil
	})
}

// Copy saves a new profile with every restriction of the source: dimensions,
// field policies and rules, disabled ones too. Users stay with the source. It
// is all or nothing: a copy that lacks a restriction would let its users see
// more than the source does.
func (s *Service) Copy(ctx context.Context, sourceID id.ID, code, name string) (*SecurityProfile, error) {
	return s.create(ctx, func(ctx context.Context) (*SecurityProfile, []*PolicyRule, error) {
		source, err := s.Profiles.Lock(ctx, sourceID)
		if err != nil {
			return nil, nil, err
		}
		profile := &SecurityProfile{
			Code: code, Name: name, Description: source.Description,
			Dimensions: source.Dimensions, EntityDimensions: source.EntityDimensions, FieldPolicies: source.FieldPolicies,
		}
		return profile, source.PolicyRules, s.validate(ctx, profile)
	})
}

// create saves the profile that prepare returns, with copies of the rules, and
// returns it as stored.
func (s *Service) create(ctx context.Context, prepare func(context.Context) (*SecurityProfile, []*PolicyRule, error)) (*SecurityProfile, error) {
	var stored *SecurityProfile
	err := s.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		profile, rules, err := prepare(ctx)
		if err != nil {
			return err
		}
		if err := s.Profiles.Create(ctx, profile); err != nil {
			return err
		}
		if err := s.record(ctx, profile, ActionCreate, nil, profileValues(profile)); err != nil {
			return err
		}
		for _, source := range rules {
			rule := *source
			rule.ID, rule.ProfileID = id.New(), profile.ID
			if err := s.Rules.Create(ctx, &rule); err != nil {
				return err
			}
			if err := s.record(ctx, profile, ActionAddRule, nil, ruleRecord(&rule, ruleValues(&rule))); err != nil {
				return err
			}
		}
		if err := s.clearProfiles(ctx); err != nil {
			return err
		}
		stored, err = s.Profiles.GetByID(ctx, profile.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// Update applies a change to the profile as it is under the lock and returns
// it as stored.
func (s *Service) Update(ctx context.Context, profileID id.ID, apply func(*SecurityProfile)) (*SecurityProfile, error) {
	var stored *SecurityProfile
	err := s.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		profile, err := s.Profiles.Lock(ctx, profileID)
		if err != nil {
			return err
		}
		before := profileValues(profile)
		apply(profile)
		if err := s.validate(ctx, profile); err != nil {
			return err
		}
		fields, changes := diffValues(before, profileValues(profile))
		if len(fields) == 0 {
			stored = profile
			return nil
		}
		if err := s.Profiles.Update(ctx, profile); err != nil {
			return err
		}
		if err := s.record(ctx, profile, ActionUpdate, fields, changes); err != nil {
			return err
		}
		if err := s.clearProfiles(ctx); err != nil {
			return err
		}
		stored, err = s.Profiles.GetByID(ctx, profileID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// Delete removes a profile. The record names the users who had it: without a
// profile nothing restricts them.
func (s *Service) Delete(ctx context.Context, profileID id.ID) error {
	return s.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		profile, err := s.Profiles.Lock(ctx, profileID)
		if err != nil {
			return err
		}
		if profile.IsSystem {
			return apperror.NewBusinessRule("CANNOT_DELETE_SYSTEM_PROFILE", "Cannot delete system security profile")
		}
		users, err := s.Profiles.ReleaseUsers(ctx, profileID)
		if err != nil {
			return err
		}
		if err := s.Profiles.Delete(ctx, profileID); err != nil {
			return err
		}
		changes := profileValues(profile)
		if len(users) > 0 {
			changes["userEmails"] = users
		}
		if err := s.record(ctx, profile, ActionDelete, nil, changes); err != nil {
			return err
		}
		return s.clearProfiles(ctx)
	})
}

// AssignUser gives the user this profile instead of the one they had. Both
// profiles record it.
func (s *Service) AssignUser(ctx context.Context, userID, profileID id.ID) error {
	return s.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		email, err := s.Profiles.LockUser(ctx, userID)
		if err != nil {
			return err
		}
		profile, err := s.Profiles.Lock(ctx, profileID)
		if err != nil {
			return err
		}
		previous, assigned, err := s.Profiles.AssignToUser(ctx, userID, profileID)
		if err != nil {
			return err
		}
		for _, old := range previous {
			changes := userValues(userID, email)
			changes["newProfile"] = profile.Name
			if err := s.record(ctx, &SecurityProfile{ID: old.ID, Code: old.Code}, ActionRemoveUser, nil, changes); err != nil {
				return err
			}
		}
		if assigned {
			changes := userValues(userID, email)
			if len(previous) > 0 {
				changes["previousProfile"] = previous[0].Name
			}
			if err := s.record(ctx, profile, ActionAssignUser, nil, changes); err != nil {
				return err
			}
		}
		if !assigned && len(previous) == 0 {
			return nil
		}
		return s.clearUser(ctx, userID)
	})
}

// RemoveUser takes the profile away from the user.
func (s *Service) RemoveUser(ctx context.Context, userID, profileID id.ID) error {
	return s.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		email, err := s.Profiles.LockUser(ctx, userID)
		if err != nil {
			return err
		}
		profile, err := s.Profiles.Lock(ctx, profileID)
		if err != nil {
			return err
		}
		removed, err := s.Profiles.RemoveFromUser(ctx, userID, profileID)
		if err != nil || !removed {
			return err
		}
		if err := s.record(ctx, profile, ActionRemoveUser, nil, userValues(userID, email)); err != nil {
			return err
		}
		return s.clearUser(ctx, userID)
	})
}

// CreateRule adds a rule to its profile and returns it as stored. The caller
// has validated the rule.
func (s *Service) CreateRule(ctx context.Context, rule *PolicyRule) (*PolicyRule, error) {
	var stored *PolicyRule
	err := s.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		profile, err := s.Profiles.Lock(ctx, rule.ProfileID)
		if err != nil {
			return err
		}
		if err := s.Rules.Create(ctx, rule); err != nil {
			return err
		}
		if err := s.record(ctx, profile, ActionAddRule, nil, ruleRecord(rule, ruleValues(rule))); err != nil {
			return err
		}
		if err := s.clearProfiles(ctx); err != nil {
			return err
		}
		stored, err = s.Rules.GetByID(ctx, rule.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// UpdateRule applies a change to a rule of the profile as it is under the lock
// and returns it as stored. apply also validates the result.
func (s *Service) UpdateRule(ctx context.Context, profileID, ruleID id.ID, apply func(*PolicyRule) error) (*PolicyRule, error) {
	var stored *PolicyRule
	err := s.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		profile, rule, err := s.lockRule(ctx, profileID, ruleID)
		if err != nil {
			return err
		}
		before, old := ruleValues(rule), *rule
		if err := apply(rule); err != nil {
			return err
		}
		fields, changes := diffValues(before, ruleValues(rule))
		if len(fields) == 0 {
			stored = rule
			return nil
		}
		if err := s.Rules.Update(ctx, rule); err != nil {
			return err
		}
		if err := s.record(ctx, profile, ActionUpdateRule, fields, ruleRecord(&old, changes)); err != nil {
			return err
		}
		if err := s.clearRule(ctx, ruleID); err != nil {
			return err
		}
		stored, err = s.Rules.GetByID(ctx, ruleID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// DeleteRule removes a rule of the profile.
func (s *Service) DeleteRule(ctx context.Context, profileID, ruleID id.ID) error {
	return s.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		profile, rule, err := s.lockRule(ctx, profileID, ruleID)
		if err != nil {
			return err
		}
		if err := s.Rules.Delete(ctx, ruleID); err != nil {
			return err
		}
		if err := s.record(ctx, profile, ActionDeleteRule, nil, ruleRecord(rule, ruleValues(rule))); err != nil {
			return err
		}
		return s.clearRule(ctx, ruleID)
	})
}

// Rule returns a rule of the profile.
func (s *Service) Rule(ctx context.Context, profileID, ruleID id.ID) (*PolicyRule, error) {
	rule, err := s.Rules.GetByID(ctx, ruleID)
	if err != nil {
		return nil, err
	}
	if rule.ProfileID != profileID {
		return nil, apperror.NewNotFound("policy_rule", ruleID.String())
	}
	return rule, nil
}

func (s *Service) lockRule(ctx context.Context, profileID, ruleID id.ID) (*SecurityProfile, *PolicyRule, error) {
	profile, err := s.Profiles.Lock(ctx, profileID)
	if err != nil {
		return nil, nil, err
	}
	rule, err := s.Rule(ctx, profileID, ruleID)
	if err != nil {
		return nil, nil, err
	}
	return profile, rule, nil
}

func (s *Service) validate(ctx context.Context, profile *SecurityProfile) error {
	if err := profile.Validate(ctx); err != nil {
		return err
	}
	return profile.ValidateFieldPolicies(s.Fields)
}

func (s *Service) clearProfiles(ctx context.Context) error {
	return s.afterCommit(ctx, func() {
		if s.Provider != nil {
			s.Provider.InvalidateAll()
		}
	})
}

func (s *Service) clearUser(ctx context.Context, userID id.ID) error {
	return s.afterCommit(ctx, func() {
		if s.Provider != nil {
			s.Provider.Invalidate(userID)
		}
	})
}

func (s *Service) clearRule(ctx context.Context, ruleID id.ID) error {
	return s.afterCommit(ctx, func() {
		if s.Programs != nil {
			s.Programs.InvalidateCache(ruleID.String())
		}
		if s.Provider != nil {
			s.Provider.InvalidateAll()
		}
	})
}

func (s *Service) afterCommit(ctx context.Context, clearCaches func()) error {
	if err := tx.OnCommit(ctx, func(context.Context) { clearCaches() }); err != nil {
		return fmt.Errorf("clear security caches: %w", err)
	}
	return nil
}
