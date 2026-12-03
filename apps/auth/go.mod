module seller-ops/server

go 1.25.0

require (
	github.com/coreos/go-oidc/v3 v3.14.1
	golang.org/x/oauth2 v0.30.0
)

require (
	filippo.io/edwards25519 v1.1.0 // indirect
	github.com/go-jose/go-jose/v4 v4.0.5 // indirect
	golang.org/x/crypto v0.37.0 // indirect
)

require (
	connectrpc.com/connect v1.18.1
	github.com/go-sql-driver/mysql v1.8.1
	google.golang.org/protobuf v1.36.6
	seller-ops/contracts v0.0.0
	seller-ops/rpccompat v0.0.0
)

replace seller-ops/contracts => ../../proto/gen/go

replace seller-ops/rpccompat => ../../packages/rpccompat
