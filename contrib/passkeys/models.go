package passkeys

import (
	"time"

	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

// Passkey is a WebAuthn credential of a user.
type Passkey struct {
	orm.Model
	UserID int64 `foundry:"BigIntegerField,db_index=true,column=user_id"`
	// Joined is when the user was created, so that a new user who gets the id
	// of a deleted one does not get its passkeys.
	Joined int64 `foundry:"BigIntegerField,column=joined"`
	// CredentialHash indexes the credential id, which may be too long to.
	CredentialHash string     `foundry:"CharField,max_length=64,unique,column=credential_hash"`
	CredentialID   string     `foundry:"TextField,column=credential_id"`
	PublicKey      string     `foundry:"TextField,column=public_key"`
	Algorithm      int        `foundry:"IntegerField,column=algorithm"`
	SignCount      int64      `foundry:"BigIntegerField,column=sign_count"`
	UserHandle     string     `foundry:"CharField,max_length=64,column=user_handle"`
	RPID           string     `foundry:"CharField,max_length=255,column=rp_id"`
	Name           string     `foundry:"CharField,max_length=100,column=name"`
	Created        time.Time  `foundry:"DateTimeField,auto_now_add,column=created"`
	LastUsed       *time.Time `foundry:"DateTimeField,null,blank,column=last_used"`
}

// Meta sets the table name.
func (Passkey) Meta() orm.Meta {
	return orm.Meta{TableName: "foundry_passkey", Ordering: []string{"ID"}}
}

// usedChallenge makes a challenge work only once.
type usedChallenge struct {
	orm.Model
	Challenge string `foundry:"CharField,max_length=100,unique,column=challenge"`
	Expires   int64  `foundry:"BigIntegerField,db_index=true,column=expires"`
}

func (usedChallenge) Meta() orm.Meta { return orm.Meta{TableName: "foundry_passkey_challenge"} }

// Importing the package makes "migrate" create the tables.
func init() {
	orm.Register[Passkey]()
	orm.Register[usedChallenge]()
	if schema, err := orm.SchemaFor[Passkey](); err == nil {
		migrations.RegisterModelPrerequisite(schema)
	}
	if schema, err := orm.SchemaFor[usedChallenge](); err == nil {
		migrations.RegisterModelPrerequisite(schema)
	}
}
