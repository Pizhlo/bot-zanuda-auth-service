package model

import "github.com/google/uuid"

// DecisionRecord хранит проверенную операцию и результат для последующего поиска по DecisionID.
type DecisionRecord struct {
	DecisionID           uuid.UUID
	RequestID            uuid.UUID
	ClientID             string
	SubjectID            uuid.UUID
	Checks               []StoredCheck
	PolicyVersion        string
	AuthorizationModelID string
}

// StoredCheck хранит полные причины независимо от настроек выдачи.
type StoredCheck struct {
	DecisionCheck
	CheckedObject   *string          `json:"checked_object"`
	CheckedRelation *string          `json:"checked_relation"`
	Result          string           `json:"result"`
	Reasons         []DecisionReason `json:"reasons"`
}

// RelationCheck задаёт одну пару для серверного BatchCheck OpenFGA.
type RelationCheck struct {
	ID, User, Relation, Object string
}
