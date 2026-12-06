package assistant

import "node-herder/utils/storage"

type Repository interface {
	SaveConversation(conv *Conversation) error
	LoadConversation(id string) (*Conversation, error)
	ListConversations() ([]ConversationSummary, error)
	DeleteConversation(id string) error
	Snapshot() (storage.Snapshot, error)
	Close() error
}
