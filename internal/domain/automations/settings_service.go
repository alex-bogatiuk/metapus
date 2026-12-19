package automations

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

// SettingsService validates account and channel settings before persistence.
type SettingsService struct {
	accounts AccountRepository
	channels ChannelRepository
}

func NewSettingsService(accounts AccountRepository, channels ChannelRepository) *SettingsService {
	return &SettingsService{accounts: accounts, channels: channels}
}

func (s *SettingsService) CreateAccount(ctx context.Context, req CreateAccountRequest) (*Account, error) {
	req.Normalize()
	if err := req.Validate(ctx); err != nil {
		return nil, err
	}
	if err := req.AccountType.ValidateConfig(req.Config); err != nil {
		return nil, err
	}
	return s.accounts.Create(ctx, req)
}

func (s *SettingsService) UpdateAccount(ctx context.Context, accountID id.ID, req UpdateAccountRequest) (*Account, error) {
	req.Normalize()
	if err := req.Validate(ctx); err != nil {
		return nil, err
	}
	account, err := s.accounts.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if err := account.AccountType.ValidateConfig(req.Config); err != nil {
		return nil, err
	}
	return s.accounts.Update(ctx, accountID, req)
}

func (s *SettingsService) validateChannelAccount(ctx context.Context, accountID id.ID, destination map[string]any) error {
	account, err := s.accounts.GetByIDForShare(ctx, accountID)
	if apperror.IsNotFound(err) {
		return apperror.NewValidation("account does not exist").WithDetail("field", "accountId")
	}
	if err != nil {
		return err
	}
	return account.AccountType.ValidateDestination(destination)
}

func (s *SettingsService) CreateChannel(ctx context.Context, req CreateChannelRequest) (*Channel, error) {
	req.Normalize()
	if err := req.Validate(ctx); err != nil {
		return nil, err
	}
	var channel *Channel
	err := (tenant.ContextTxManager{}).RunInTransaction(ctx, func(ctx context.Context) error {
		if err := s.validateChannelAccount(ctx, req.AccountID, req.Destination); err != nil {
			return err
		}
		var err error
		channel, err = s.channels.Create(ctx, req)
		return err
	})
	return channel, err
}

func (s *SettingsService) UpdateChannel(ctx context.Context, channelID id.ID, req UpdateChannelRequest) (*Channel, error) {
	req.Normalize()
	if err := req.Validate(ctx); err != nil {
		return nil, err
	}
	var channel *Channel
	err := (tenant.ContextTxManager{}).RunInTransaction(ctx, func(ctx context.Context) error {
		if err := s.validateChannelAccount(ctx, req.AccountID, req.Destination); err != nil {
			return err
		}
		var err error
		channel, err = s.channels.Update(ctx, channelID, req)
		return err
	})
	return channel, err
}
