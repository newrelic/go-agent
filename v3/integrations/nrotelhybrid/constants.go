package nrotelhybrid

// OTel semantic convention attribute keys used by this package.
//
// These are hardcoded rather than imported from go.opentelemetry.io/otel/semconv
// because the bridge spec (Tracing-API.md) requires mapping both the current
// stable semantic convention and legacy "pinned" versions side by side, and a
// single semconv/vX.Y.Z package only exposes one version's keys at a time.
const (
	// shared attributes

	AttrServerAddress = "server.address" // HTTP Client v1.17, DB Client v1.25 (DB/Redis/Mongo)
	AttrServerPort    = "server.port"    // HTTP Client v1.17, DB Client v1.25 (DB/Redis/Mongo)
	AttrNetPeerName   = "net.peer.name"  // HTTP Client v1.23, DB Client v1.17 (DB/Redis/Mongo)
	AttrNetPeerPort   = "net.peer.port"  // HTTP Client v1.23, DB Client v1.17 (DB/Redis/Mongo/Dynamo)

	// specific attributes

	AttrHTTPStatusCode = "http.status_code" // OTEL HTTP Client v1.17
	AttrHTTPStatusText = "http.status_text" // OTEL HTTP Client v1.17
	AttrHTTPMethod     = "http.method"      // OTEL HTTP Client v1.17
	AttrHTTPURL        = "http.url"         // OTEL HTTP Client v1.17

	AttrHTTPResponseStatusCode = "http.response.status_code" // OTEL HTTP Client v1.23
	AttrHTTPResponseStatusText = "http.response.status_text" // OTEL HTTP Client v1.23
	AttrHTTPRequestMethod      = "http.request.method"       // OTEL HTTP Client v1.23
	AttrURLFull                = "url.full"                  // OTEL HTTP Client v1.23

	AttrHTTPRoute   = "http.route"    // OTEL HTTP Server v1.20/v1.23
	AttrNetHostName = "net.host.name" // OTEL HTTP Server v1.20
	AttrNetHostPort = "net.host.port" // OTEL HTTP Server v1.20

	AttrDBSystemName     = "db.system.name"     // OTEL DB Client v1.25 (DB/Redis/Mongo)
	AttrDBNamespace      = "db.namespace"       // OTEL DB Client v1.25 (DB/Mongo)
	AttrDBCollectionName = "db.collection.name" // OTEL DB Client v1.25 (DB/Redis/Mongo)
	AttrDBOperationName  = "db.operation.name"  // OTEL DB Client v1.25 (DB/Redis/Mongo)

	AttrDBSystem    = "db.system"    // OTEL DB Client v1.17 (DB/Redis/Mongo/Dynamo)
	AttrDBName      = "db.name"      // OTEL DB Client v1.17 (DB/Redis/Mongo/Dynamo)
	AttrDBSQLTable  = "db.sql.table" // OTEL DB Client v1.17 (SQL only)
	AttrDBOperation = "db.operation" // OTEL DB Client v1.17 (DB/Redis/Mongo/Dynamo)
	AttrDBStatement = "db.statement" // OTEL DB Client v1.17 and v1.25 (DB/Redis/Mongo)

	AttrMessagingDestinationName    = "messaging.destination.name"                 // OTEL Messaging Consumer v1.24/v1.30, SQS Producer v1.17
	AttrMessagingDestination        = "messaging.destination"                      // OTEL Messaging Consumer v1.17
	AttrMessagingKafkaMessageKey    = "messaging.kafka.message.key"                // OTEL Messaging Producer/Consumer v1.24/v1.30
	AttrMessagingRabbitMQRoutingKey = "messaging.rabbitmq.destination.routing_key" // OTEL Messaging Producer/Consumer v1.17/v1.24/v1.30
	AttrMessagingConversationID     = "messaging.message.conversation_id"          // OTEL Messaging Producer v1.17/v1.24/v1.30
	AttrMessagingSystem             = "messaging.system"                           // OTEL Messaging Producer v1.17/v1.24/v1.30
	AttrMessagingDestinationKind    = "messaging.destination_kind"                 // OTEL Messaging Producer v1.17
	AttrMessagingOperationType      = "messaging.operation.type"                   // OTEL Messaging Producer v1.30
	AttrMessagingOperation          = "messaging.operation"                        // OTEL Messaging Producer v1.24

	// Event Names
	AttrEventException = "exception" // Need to find exact documentation

	// Error Attributes
	AttrExceptionMessage = "exception.message"
	AttrExceptionType    = "exception.type"

	// Instrumentation Scope Attributes
	AttrOTelScopeName    = "otel.scope.name"
	AttrOTelScopeVersion = "otel.scope.version"
	// Legacy aliases of otel.scope.*
	AttrOTelLibraryName    = "otel.library.name"
	AttrOTelLibraryVersion = "otel.library.version"
)

// NR segment/transaction attribute keys used by this package.
const (
	NRHTTPStatusCode = "http.statusCode"
	NRHTTPStatusText = "http.statusText"
	NRProcedure      = "procedure"
	NRRequestMethod  = "request.method"
	NRHTTPRoute      = "http.route"
	NRHTTPUrl        = "http.url"
	NRHost           = "host"
	NRPort           = "port"

	NRProduct      = "product"
	NRDatabaseName = "database_name"
	NRPortPathOrID = "port_path_or_id"

	NRMessageQueueName  = "message.queueName"
	NRMessageRoutingKey = "message.routingKey"
	NRRoutingKey        = "routingKey"
	NRCorrelationID     = "correlation_id"

	NRErrorMessage = "error.message"
)

// OTELToNRHTTPAttributeMap maps OTel HTTP client/server attribute keys to their
// NR segment attribute equivalents (OTel HTTP Client v1.17 and v1.23).
// TODO: If it contains an attribute from both 1.17 and 1.23 it might overwrite.
var OTELToNRHTTPAttributeMap = map[string]string{
	// OTEL HTTP Client 1.17
	AttrHTTPStatusCode: NRHTTPStatusCode,
	AttrHTTPStatusText: NRHTTPStatusText,
	AttrHTTPMethod:     NRProcedure,
	AttrHTTPURL:        NRHTTPUrl,
	AttrServerAddress:  NRHost,
	AttrServerPort:     NRPort,
	// OTEL HTTP Client 1.23
	AttrHTTPResponseStatusCode: NRHTTPStatusCode,
	AttrHTTPResponseStatusText: NRHTTPStatusText,
	AttrHTTPRequestMethod:      NRProcedure,
	AttrURLFull:                NRHTTPUrl,
	AttrNetPeerName:            NRHost,
	AttrNetPeerPort:            NRPort,
}

// OTELToNRHTTPServerAttributeMap maps OTel HTTP server attribute keys to their
// NR attribute equivalents (OTel HTTP Server v1.20 and v1.23).
var OTELToNRHTTPServerAttributeMap = map[string]string{
	// OTEL HTTP Server v1.23
	AttrHTTPResponseStatusCode: NRHTTPStatusCode,
	AttrHTTPRequestMethod:      NRRequestMethod,
	AttrServerPort:             NRPort,
	AttrHTTPRoute:              NRHTTPRoute,
	AttrServerAddress:          NRHost,
	// OTEL HTTP Server v1.20
	AttrHTTPStatusCode: NRHTTPStatusCode,
	AttrHTTPMethod:     NRRequestMethod,
	AttrNetHostPort:    NRPort,
	AttrNetHostName:    NRHost,
}

// OTELToNRDBAttributeMap maps OTel DB client attribute keys to their NR
// datastore segment attribute equivalents (OTel DB/Redis/Mongo/Dynamo Client
// v1.17 and v1.25).
var OTELToNRDBAttributeMap = map[string]string{
	// OTEL DB Client v1.25 (DB/Redis/Mongo)
	AttrDBSystemName:  NRProduct,
	AttrDBNamespace:   NRDatabaseName, // Not used by Redis
	AttrServerAddress: NRHost,
	AttrServerPort:    NRPortPathOrID,
	// OTEL DB Client v1.17 (DB/Redis/Mongo/Dynamo)
	AttrDBSystem:    NRProduct,
	AttrDBName:      NRDatabaseName,
	AttrNetPeerName: NRHost, // Not used by Dynamo
	AttrNetPeerPort: NRPortPathOrID,
}

// OTELToNRMessagingConsumerAttributeMap maps OTel messaging consumer attribute
// keys to their NR segment attribute equivalents (OTel Messaging Consumer
// v1.17, v1.24, and v1.30).
var OTELToNRMessagingConsumerAttributeMap = map[string]string{
	// OTEL Messaging Consumer v1.17/v1.24/v1.30
	AttrMessagingRabbitMQRoutingKey: NRMessageRoutingKey,
	// OTEL Messaging Consumer v1.24/v1.30
	AttrMessagingDestinationName: NRMessageQueueName,
	AttrServerAddress:            NRHost,
	AttrServerPort:               NRPort,
	AttrMessagingKafkaMessageKey: NRMessageRoutingKey, // v1.30 only
	// OTEL Messaging Consumer v1.17
	AttrMessagingDestination: NRMessageQueueName,
	AttrNetPeerName:          NRHost,
	AttrNetPeerPort:          NRPort,
}

// OTELToNRMessagingProducerAttributeMap maps OTel messaging producer attribute
// keys to their NR segment attribute equivalents (OTel Messaging Producer
// v1.17, v1.24, and v1.30).
var OTELToNRMessagingProducerAttributeMap = map[string]string{
	// OTEL Messaging Producer v1.24/v1.30
	AttrServerAddress:               NRHost,
	AttrServerPort:                  NRPort,
	AttrMessagingKafkaMessageKey:    NRRoutingKey,
	AttrMessagingRabbitMQRoutingKey: NRRoutingKey,
	AttrMessagingConversationID:     NRCorrelationID,
	// OTEL Messaging Producer v1.17
	AttrNetPeerName: NRHost,
	AttrNetPeerPort: NRPort,
}

var OTELToNRErrorAttributeMap = map[string]string{
	AttrExceptionMessage: NRErrorMessage,
}
