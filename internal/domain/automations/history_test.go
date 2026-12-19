package automations

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func TestHistoryEntryCheckReplay(t *testing.T) {
	channel, text, empty := id.New(), "message", ""
	require.NoError(t, (&HistoryEntry{ChannelID: &channel, RenderedPayload: &text}).CheckReplay())
	require.ErrorContains(t, (&HistoryEntry{RenderedPayload: &text}).CheckReplay(), "только отправку в канал")
	require.ErrorContains(t, (&HistoryEntry{ChannelID: &channel}).CheckReplay(), "нет текста")
	require.ErrorContains(t, (&HistoryEntry{ChannelID: &channel, RenderedPayload: &empty}).CheckReplay(), "нет текста")
}
