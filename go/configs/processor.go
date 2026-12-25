// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/integrations"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// ProcessorType represents the type of processor.
type ProcessorType int

const (
	ProcessorTypeHTTP ProcessorType = iota
	ProcessorTypeDelayed
	ProcessorTypeApproval
	ProcessorTypeIntegration
)

type Processor struct {
	proto *model_pb.Processor
	// Lambdas holds the lambda definitions for HTTP processors.
	// This is nil for non-HTTP processor types.
	Lambdas []*Lambda
	// processorType indicates what kind of processor this is.
	processorType ProcessorType
	// maxRetries stores the max retries value for HTTP/Integration processors.
	maxRetries uint32
	// maxExecutionTimeMs stores the max execution time for HTTP/Integration processors.
	maxExecutionTimeMs uint64
}

// newProcessor validates and creates a new Processor instance from the given model_pb.Processor.
func newProcessor(proc *model_pb.Processor) (*Processor, error) {
	p := &Processor{
		proto: proc,
	}

	// Determine processor type and validate accordingly
	switch t := proc.GetType().(type) {
	case *model_pb.Processor_Http:
		p.processorType = ProcessorTypeHTTP
		if err := p.initHTTPProcessor(t.Http); err != nil {
			return nil, err
		}

	case *model_pb.Processor_Delayed:
		p.processorType = ProcessorTypeDelayed
		// Delayed processor validation - duration_ms should be positive
		if t.Delayed.GetDurationMs() == 0 {
			return nil, fmt.Errorf("duration_ms is required for delayed processor")
		}

	case *model_pb.Processor_Approval:
		p.processorType = ProcessorTypeApproval
		// Approval processor - no specific validation yet

	case *model_pb.Processor_Integration:
		p.processorType = ProcessorTypeIntegration
		if err := p.initIntegrationProcessor(t.Integration); err != nil {
			return nil, err
		}

	case nil:
		return nil, fmt.Errorf("processor type must be specified (http, delayed, approval, or integration)")

	default:
		return nil, fmt.Errorf("unknown processor type: %T", t)
	}

	return p, nil
}

// initHTTPProcessor initializes the HTTP processor from the HttpProcessor message.
func (p *Processor) initHTTPProcessor(http *model_pb.HttpProcessor) error {
	if err := p.initLambdas(http.GetLambdas()); err != nil {
		return err
	}
	p.maxRetries = http.GetMaxRetries()
	p.maxExecutionTimeMs = http.GetMaxExecutionTimeMs()
	return nil
}

// initIntegrationProcessor resolves the registry definition for the named
// integration and synthesizes a single Lambda with its LambdaTarget URL, so
// the rest of the pipeline can dispatch it through the same path as an HTTP
// processor.
func (p *Processor) initIntegrationProcessor(ip *model_pb.IntegrationProcessor) error {
	name := ip.GetIntegration()
	if name == "" {
		return fmt.Errorf("integration name is required for integration processor")
	}
	if ip.GetOperation() == "" {
		return fmt.Errorf("operation is required for integration processor")
	}
	def := integrations.Get(name)
	if def == nil {
		return fmt.Errorf("unknown integration %q (not in registry)", name)
	}
	// Validate operation against the registry.
	known := false
	for _, op := range def.Operations {
		if op == ip.GetOperation() {
			known = true
			break
		}
	}
	if !known {
		return fmt.Errorf("integration %q does not support operation %q", name, ip.GetOperation())
	}

	if err := p.initLambdas([]*model_pb.Lambda{{Url: def.LambdaTarget}}); err != nil {
		return fmt.Errorf("integration %q: %w", name, err)
	}
	p.maxRetries = ip.GetMaxRetries()
	p.maxExecutionTimeMs = ip.GetMaxExecutionTimeMs()
	return nil
}

// initLambdas initializes the Lambdas slice from the given proto lambdas.
func (p *Processor) initLambdas(lambdasProto []*model_pb.Lambda) error {
	if len(lambdasProto) == 0 {
		return fmt.Errorf("at least one lambda is required for HTTP processor")
	}

	urls := make(map[string]struct{})
	lambdas := make([]*Lambda, 0, len(lambdasProto))

	for _, l := range lambdasProto {
		if l.GetUrl() == "" {
			return fmt.Errorf("url is required for lambda within processor")
		}
		lambda, err := newLambda(l)
		if err != nil {
			return fmt.Errorf("invalid lambda for processor: %v", err)
		}

		if _, ok := urls[l.GetUrl()]; ok {
			return fmt.Errorf("duplicate url '%s' in processor", l.GetUrl())
		}
		urls[l.GetUrl()] = struct{}{}
		lambdas = append(lambdas, lambda)
	}

	p.Lambdas = lambdas
	return nil
}

// Type returns the processor type.
func (p *Processor) Type() ProcessorType {
	return p.processorType
}

// IsHTTP returns true if this is an HTTP processor.
func (p *Processor) IsHTTP() bool {
	return p.processorType == ProcessorTypeHTTP
}

// IsDelayed returns true if this is a delayed processor.
func (p *Processor) IsDelayed() bool {
	return p.processorType == ProcessorTypeDelayed
}

// IsApproval returns true if this is an approval processor.
func (p *Processor) IsApproval() bool {
	return p.processorType == ProcessorTypeApproval
}

// IsIntegration returns true if this is an integration processor.
func (p *Processor) IsIntegration() bool {
	return p.processorType == ProcessorTypeIntegration
}

// Integration returns the IntegrationProcessor proto for integration
// processors, or nil for other types. Use IsIntegration to discriminate.
func (p *Processor) Integration() *model_pb.IntegrationProcessor {
	return p.proto.GetIntegration()
}

// DelayDurationMs returns the delay duration for delayed processors.
// Returns 0 for non-delayed processors.
func (p *Processor) DelayDurationMs() uint64 {
	if delayed := p.proto.GetDelayed(); delayed != nil {
		return delayed.GetDurationMs()
	}
	return 0
}

// MaxRetries returns the configured maximum retries for HTTP processors.
// Returns 0 for non-HTTP processors.
func (p *Processor) MaxRetries() uint32 {
	return p.maxRetries
}

// MaxExecutionTimeMs returns the configured maximum execution time in milliseconds for HTTP processors.
// Returns 0 for non-HTTP processors.
func (p *Processor) MaxExecutionTimeMs() uint64 {
	return p.maxExecutionTimeMs
}

// InputSchema returns the processor's input schema, or nil if not defined.
func (p *Processor) InputSchema() map[string]*model_pb.FieldSchema {
	return p.proto.GetInputSchema()
}

// OutputSchema returns the processor's output schema, or nil if not defined.
func (p *Processor) OutputSchema() map[string]*model_pb.FieldSchema {
	return p.proto.GetOutputSchema()
}

// Documentation returns the reference/link to the processor's markdown documentation.
func (p *Processor) Documentation() string {
	return p.proto.GetDocumentation()
}

// Configuration returns the processor's configuration schema, or nil if not defined.
func (p *Processor) Configuration() map[string]*model_pb.FieldSchema {
	return p.proto.GetConfiguration()
}

// ConfigurationValues returns the processor's actual configuration values, or nil if not defined.
func (p *Processor) ConfigurationValues() *structpb.Struct {
	return p.proto.GetConfigurationValues()
}

// SecretConfigurationValues returns secret configuration values for this
// processor, or nil when not defined.
func (p *Processor) SecretConfigurationValues() map[string]*common_pb.SecretValue {
	return p.proto.GetSecretConfigurationValues()
}

// Proto exposes the underlying protobuf for serialization needs.
func (p *Processor) Proto() *model_pb.Processor {
	return p.proto
}
