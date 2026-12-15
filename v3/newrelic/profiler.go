// Copyright 2022 New Relic Corporation. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package newrelic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/pprof/profile"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

const profilingSupportabilityMetricBaseName = "Supportability/Go/Profiling/"
const profilingSupportabilityMetricEnabled = "enabled" // value: just record name (enabled|disabled); plus one for each enabled type name
const profilingSupportabilityMetricDisabled = "disabled"
const profilingSupportabilityMetricDuration = "Duration" // value: duration profiling ran in milliseconds

const (
	profileNilDest byte = iota
	profileLocalFile
	profileIngestPPROF
)

func reportProfilingSupportabilityDisabled(ms *metricTable) {
	supportMetric(ms, true, profilingSupportabilityMetricBaseName+profilingSupportabilityMetricDisabled)
}

func createProfilingSupportabilityMetrics(ms *metricTable, id string) {
	pc, err := findProfiler(id, false)
	if err != nil {
		return
	}

	if !pc.configStateReported {
		supportMetric(ms, pc.isEnabled, profilingSupportabilityMetricBaseName+profilingSupportabilityMetricEnabled)
		supportMetric(ms, !pc.isEnabled, profilingSupportabilityMetricBaseName+profilingSupportabilityMetricDisabled)
		if pc.delayToStop > 0 {
			ms.addValue(profilingSupportabilityMetricDuration, "", float64(pc.delayToStop)/float64(time.Millisecond), forced)
		}
		titleCaser := cases.Title(language.English)
		for _, profileType := range pc.selected.Strings() {
			supportMetric(ms, true, profilingSupportabilityMetricBaseName+titleCaser.String(profileType))
		}
		pc.configStateReported = true
	}

	if !pc.lastStarted.IsZero() && !pc.durationReported && !pc.isRunning {
		// the profiler has stopped, but we haven't reported the duration yet. Do it now.
		ms.addValue(profilingSupportabilityMetricDuration, "", float64(time.Since(pc.lastStarted))/float64(time.Millisecond), forced)
		pc.durationReported = true
	}
}

type profilerAuditRecord struct {
	EventType  string         `json:"event_type"`
	HarvestSeq int64          `json:"harvest_seq"`
	SampleSeq  int            `json:"sample_seq"`
	Reason     string         `json:"error,omitempty"`
	Attributes int            `json:"attr_count"`
	RawData    map[string]any `json:"raw_data,omitempty"`
}

func auditQty(audit io.Writer, eventType string, harvestNumber int64, samples int) {
	if audit != nil {
		if b, jerr := json.Marshal(profilerAuditRecord{
			EventType:  "INFO_QTY:" + eventType,
			HarvestSeq: harvestNumber,
			Attributes: samples,
		}); jerr == nil {
			audit.Write(b)
			audit.Write([]byte{'\n'})
		}
	}
}

func auditLog(audit io.Writer, format string, data ...any) {
	if audit != nil {
		if b, jerr := json.Marshal(profilerAuditRecord{
			EventType: "INFO",
			Reason:    fmt.Sprintf(format, data...),
		}); jerr == nil {
			audit.Write(b)
			audit.Write([]byte{'\n'})
		}
	}
}

func profilerError(a *app, audit io.Writer, eventType string, harvestSeq int64, err error, debug bool, format string, data ...any) {
	if debug {
		fmt.Printf("ERROR "+format, data...)
		fmt.Println(err.Error())
	} else {
		a.Error(fmt.Sprintf(format, data...), map[string]any{
			"event-type": eventType,
			"reason":     err.Error(),
		})
		if audit != nil {
			auditError(audit, eventType, harvestSeq, err, format, data...)
		}
	}
}

func auditError(audit io.Writer, eventType string, harvestSeq int64, e error, format string, data ...any) {
	if audit != nil {
		m := fmt.Sprintf(format, data...)
		if b, jerr := json.Marshal(profilerAuditRecord{
			EventType:  eventType,
			HarvestSeq: harvestSeq,
			Reason:     fmt.Sprintf("%s: %v", m, e.Error()),
		}); jerr == nil {
			audit.Write(b)
			audit.Write([]byte{'\n'})
		}
	}
}

type profilerConfig struct {
	lock              sync.RWMutex // protects creation of the ticker and access to map
	segLock           sync.RWMutex // protects access to segment list
	sampleTicker      *time.Ticker // once made, only read by monitor goroutine
	cpuReportTicker   *time.Ticker // once made, only read by monitor goroutine
	delayToStart      time.Duration
	delayToStop       time.Duration
	isRunning         bool
	matchSpans        bool
	selected          ProfilingType // which profiling types we've selected to report
	auditFile         *os.File      // debugging audit file of profile data (nil for normal production runs)
	done              chan byte
	outputDirectory   string
	outputDebug       int
	ingestSwitch      chan byte
	outputSwitch      chan string
	switchResult      chan error
	blockRate         int
	mutexRate         int
	cpuSampleRateHz   int
	ingestClient      *http.Client
	apiKey            string
	serviceName       string
	hostname          string
	entityGUID        string
	methodRpmCmd      rpmCmd
	methodRpmControls rpmControls

	// Supportability Metrics
	configStateReported bool      // we have reported out the config state (enabled, what types we report, configured duration)
	durationReported    bool      // we have reported actual duration time
	lastStarted         time.Time // when did we start the profiler (we need to report actual duration if we stop early)
	isEnabled           bool      // is the feature enabled (copy of configuration switch for supportability metric use)
}

func (p *profilerConfig) IsRunning() bool {
	p.lock.RLock()
	defer p.lock.RUnlock()
	return p.isRunning
}

func (p *profilerConfig) SetRunning(state bool) {
	p.lock.Lock()
	p.isRunning = state
	if state {
		p.lastStarted = time.Now()
		p.durationReported = false
	}
	p.lock.Unlock()
}

func (a *app) UpdateProfiler() {
	if a == nil {
		return
	}
	a.Debug("trying to get profiler configuration data", nil)

	reply, err := a.getState()
	if err == nil {
		a.profiler.lock.Lock()
		a.profiler.entityGUID = reply.Reply.EntityGUID
		a.profiler.methodRpmCmd.Collector = reply.Reply.Collector
		a.profiler.methodRpmCmd.RunID = reply.Reply.RunID.String()
		a.profiler.methodRpmCmd.RequestHeadersMap = reply.Reply.RequestHeadersMap
		a.profiler.methodRpmCmd.MaxPayloadSize = reply.Reply.MaxPayloadSizeInBytes
		a.profiler.methodRpmCmd.MethodParams = make(map[string]string)
		a.profiler.lock.Unlock()
		registerProfiler(a.profiler.methodRpmCmd.RunID, &a.profiler)
		if a.run != nil && a.profiler.ableToSend() && !a.run.Config.Profiling.Enabled {
			// we got disabled, probably from server-side config
			a.Info("shutting down profiler due to configuration change", nil)
			a.ShutdownProfiler()
			return
		}
	}

	if a.config.Profiling.Enabled != a.profiler.isEnabled {
		a.profiler.isEnabled = a.config.Profiling.Enabled
		a.profiler.configStateReported = false
	}
}

// If an internal routine that's not called from the app object and thus doesn't have enough context
// to find the profiler on its own (say, for example, the harvester) needs to locate the running profiler
// instance, it can do so by calling this function. We do this so that we avoid assuming there will be only
// one running with a global pointer to it. We can have an arbitrary number of these (in theory, anyway,
// if not necessary a practical reason to do so), associated with their run IDs. If strict is false, and
// we can't find the exact profiler we're looking for but we can find a profiler, we'll fall back to
// returning what we can find instead of an error.
func findProfiler(agentRunID string, strict bool) (*profilerConfig, error) {
	profilerRegistryLock.Lock()
	defer profilerRegistryLock.Unlock()
	if pc, ok := registeredProfilerConfigs[agentRunID]; ok {
		return pc, nil
	}
	if len(registeredProfilerConfigs) > 0 && !strict {
		for _, pc := range registeredProfilerConfigs {
			return pc, nil
		}
	}
	return nil, fmt.Errorf("no profiler found for the specified agent run ID")
}

func registerProfiler(agentRunID string, pc *profilerConfig) {
	profilerRegistryLock.Lock()
	defer profilerRegistryLock.Unlock()
	if registeredProfilerConfigs == nil {
		registeredProfilerConfigs = make(map[string]*profilerConfig)
	}
	registeredProfilerConfigs[agentRunID] = pc
}

func deregisterProfiler(agentRunID string) {
	profilerRegistryLock.Lock()
	defer profilerRegistryLock.Unlock()
	delete(registeredProfilerConfigs, agentRunID)
}

var registeredProfilerConfigs map[string]*profilerConfig
var profilerRegistryLock sync.Mutex

func (p *profilerConfig) ableToSend() bool {
	p.lock.RLock()
	defer p.lock.RUnlock()
	return p.methodRpmCmd.Collector != "" && p.methodRpmCmd.RunID != ""
}

func (a *app) StartProfiler() {
	if a == nil {
		return
	}
	if a.config.HighSecurity {
		a.config.Logger.Error("refusing to start profiler in high security mode", nil)
		return
	}

	if a.profiler.IsRunning() {
		return
	}

	a.profiler.lock.Lock()
	a.profiler.isEnabled = true
	a.profiler.configStateReported = false
	a.profiler.delayToStart = a.config.Profiling.Delay
	a.profiler.delayToStop = a.config.Profiling.Duration
	a.profiler.selected = a.config.Profiling.SelectedProfiles
	a.profiler.blockRate = a.config.Profiling.BlockRate
	a.profiler.mutexRate = a.config.Profiling.MutexRate
	a.profiler.cpuSampleRateHz = a.config.Profiling.CPUSampleRateHz
	a.profiler.serviceName = a.config.AppName
	a.profiler.apiKey = a.config.License
	reply, err := a.getState()
	a.profiler.hostname = a.config.hostname
	a.profiler.matchSpans = a.config.Profiling.MatchSpans
	if err == nil {
		a.profiler.entityGUID = reply.Reply.EntityGUID
		a.profiler.methodRpmCmd.Collector = reply.Reply.Collector
		a.profiler.methodRpmCmd.RunID = reply.Reply.RunID.String()
		a.profiler.methodRpmCmd.RequestHeadersMap = reply.Reply.RequestHeadersMap
		a.profiler.methodRpmCmd.MaxPayloadSize = reply.Reply.MaxPayloadSizeInBytes
	}
	a.profiler.methodRpmControls.License = a.rpmControls.License // string value; make local copy we can use
	a.profiler.methodRpmControls.Client = a.rpmControls.Client   // *http.Client is goroutine-safe for us to use concurrently
	a.profiler.methodRpmControls.Logger = a.rpmControls.Logger   // logger.Logger is goroutine-safe for us to use concurrently
	a.profiler.methodRpmControls.GzipWriterPool = nil            // our data is already gzip compressed so don't let our collecter request code compress it again
	a.profiler.lock.Unlock()
	a.setProfileSampleInterval(a.config.Profiling.Interval)
	if a.profiler.methodRpmCmd.RunID != "" {
		registerProfiler(a.profiler.methodRpmCmd.RunID, &a.profiler)
	}
	a.setProfileCPUReportInterval(a.config.Profiling.CPUReportInterval)
	a.profiler.methodRpmCmd.Name = cmdPprofData
}

func (app *Application) OpenProfileAuditLog(filename string) error {
	var err error
	if app == nil || app.app == nil {
		return fmt.Errorf("nil application")
	}
	app.app.profiler.lock.Lock()
	app.app.profiler.auditFile, err = os.Create(filename)
	app.app.profiler.lock.Unlock()
	return err
}

func (app *Application) CloseProfileAuditLog() error {
	var err error
	if app == nil || app.app == nil {
		return fmt.Errorf("nil application")
	}
	app.app.profiler.lock.Lock()
	err = app.app.profiler.auditFile.Close()
	app.app.profiler.auditFile = nil
	app.app.profiler.lock.Unlock()
	return err
}

func (app *Application) SetProfileOutputDebugLevel(level int) {
	if app == nil || app.app == nil {
		return
	}
	app.app.profiler.outputDebug = level
}

// ShutdownProfiler stops the collection and reporting of profile data and stops the
// monitor background goroutine. If the waitForShutdown parameter is true, it will block
// until the monitor goroutine has completed its final harvest of profile samples and fully
// shut down before returning.
func (app *Application) ShutdownProfiler(waitForShutdown bool) {
	if app == nil || app.app == nil {
		return
	}
	app.app.ShutdownProfiler()
	if waitForShutdown {
		for app.app.profiler.IsRunning() {
			time.Sleep(time.Millisecond * 100)
		}
	}
}

func (app *app) ShutdownProfiler() {
	app.profiler.lock.Lock()
	app.profiler.isEnabled = false
	app.profiler.configStateReported = false
	app.profiler.lock.Unlock()
	app.setProfileSampleInterval(0)
	if app.profiler.IsRunning() {
		app.profiler.done <- 0
	}
}

// SetProfileCPUSampleRateHz adjusts the sample time for CPU profile data.
// Changing this value does not actually take effect until the next time the
// CPU profiler is restarted. This will be when it is explicitly started, or
// when app.ReportCPUProfileStats is called (either manually or via the periodic
// timer set in motion via the ConfigProfilingCPUReportInterval option).
func (app *Application) SetProfileCPUSampleRateHz(hz int) {
	if app == nil || app.app == nil {
		return
	}
	app.app.profiler.lock.Lock()
	app.app.profiler.cpuSampleRateHz = hz
	app.app.profiler.lock.Unlock()
}

// SetProfileCPUReportInterval adjusts the pace at which we report the collected CPU profile data, just
// like the ConfigProfilingCPUReportInverval agent configuration option does, but this allows the value
// to be adjusted at runtime at will. Setting this to 0 stops the interruption of the CPU profiler, allowing
// it to run until explicitly stopped when the overall agent profiler is shut down.
func (app *Application) SetProfileCPUReportInterval(interval time.Duration) {
	if app == nil || app.app == nil {
		return
	}

	app.app.setProfileCPUReportInterval(interval)
}

func (app *app) setProfileCPUReportInterval(interval time.Duration) {
	app.profiler.lock.Lock()
	defer app.profiler.lock.Unlock()

	if interval <= 0 {
		if app.profiler.cpuReportTicker != nil {
			app.profiler.cpuReportTicker.Stop()
		}
		return
	}

	if app.profiler.cpuReportTicker == nil {
		app.profiler.cpuReportTicker = time.NewTicker(interval)
	} else {
		app.profiler.cpuReportTicker.Reset(interval)
	}
}

// SetProfileSampleInterval adjusts the sample time for profile data.
// If set to 0, the profiler is paused entirely, but its data are not deallocated
// nor are the profiles removed. Calling this method again with a positive interval
// resumes sampling again.
//
// This does not affect sample rates for CPU data. Use SetProfileCPUSampleInterval
// and/or SetProfileCPUReportingInterval for that instead.
func (app *Application) SetProfileSampleInterval(interval time.Duration) {
	if app == nil || app.app == nil {
		return
	}

	app.app.setProfileSampleInterval(interval)
}

// SetProfileOutputDirectory changes the destination for the profiler's output so that
// all further profile data will be written to disk files in the specified directory
// instead of being sent to an ingest backend endpoint.
//
// This can be useful when debugging locally, if you want to get local profile data, or
// if you want manual control over where profile data gets reported.
func (app *Application) SetProfileOutputDirectory(dirname string) error {
	if app != nil && app.app != nil {
		app.app.profiler.outputSwitch <- dirname
		return <-app.app.profiler.switchResult
	}
	return fmt.Errorf("nil application")
}

// SetProfileOutputPPROF changes the destination for the profiler's output so that
// all further profile data will be written to a PPROF-compatible profiling signal
// endpoint. It also refreshes the linking metadata including entityGUID in case
// this needs to be updated.
func (app *Application) SetProfileOutputPPROF() error {
	if app != nil && app.app != nil {
		md := app.GetLinkingMetadata()
		app.app.profiler.lock.Lock()
		defer app.app.profiler.lock.Unlock()
		app.app.profiler.hostname = md.Hostname
		app.app.profiler.entityGUID = md.EntityGUID
		app.app.profiler.ingestSwitch <- profileIngestPPROF
		return <-app.app.profiler.switchResult
	}
	return fmt.Errorf("nil application")
}

func (app *app) setProfileSampleInterval(interval time.Duration) {
	app.profiler.lock.Lock()
	defer app.profiler.lock.Unlock()

	if interval <= 0 {
		if app.profiler.sampleTicker != nil {
			app.profiler.sampleTicker.Stop()
		}
		return
	}

	if app.profiler.sampleTicker == nil {
		app.profiler.sampleTicker = time.NewTicker(interval)
		app.profiler.done = make(chan byte)
		app.profiler.ingestSwitch = make(chan byte)
		app.profiler.outputSwitch = make(chan string)
		app.profiler.switchResult = make(chan error)
		go app.profiler.monitor(app)
	} else {
		app.profiler.sampleTicker.Reset(interval)
	}
}

func (pc *profilerConfig) isBlockSelected() bool {
	return (pc.selected & ProfilingTypeBlock) != 0
}

func (pc *profilerConfig) isCPUSelected() bool {
	return (pc.selected & ProfilingTypeCPU) != 0
}

func (pc *profilerConfig) isGoroutineSelected() bool {
	return (pc.selected & ProfilingTypeGoroutine) != 0
}

func (pc *profilerConfig) isHeapSelected() bool {
	return (pc.selected & ProfilingTypeHeap) != 0
}

func (pc *profilerConfig) isMutexSelected() bool {
	return (pc.selected & ProfilingTypeMutex) != 0
}

func (pc *profilerConfig) isThreadCreateSelected() bool {
	return (pc.selected & ProfilingTypeThreadCreate) != 0
}

func localProfileFileName(ptype string) string {
	now := time.Now()
	return fmt.Sprintf("%s.%04d-%03d-%02d%02d.*.pprof", ptype, now.Year(), now.YearDay(), now.Hour(), now.Minute())
}

func (pc *profilerConfig) monitor(a *app) {
	if pc == nil {
		return
	}

	if pc.delayToStart > 0 {
		a.Info(fmt.Sprintf("profiler delaying startup %s", a.config.Config.Profiling.Delay.String()), nil)
		time.Sleep(pc.delayToStart)
		a.Info("profiler starting after delay", nil)
	}

	var autoShutdown *time.Timer
	if pc.delayToStop > 0 {
		a.Info(fmt.Sprintf("profiler will run for %s before stopping", a.config.Config.Profiling.Duration.String()), nil)
		autoShutdown = time.NewTimer(pc.delayToStop)
	} else {
		autoShutdown = time.NewTimer(0)
		if !autoShutdown.Stop() {
			<-autoShutdown.C
		}
	}
	a.Info("profiler starting", nil)

	pc.SetRunning(true)
	defer pc.SetRunning(false)

	auditLog(pc.auditFile, "monitor started")
	if pc.isBlockSelected() {
		runtime.SetBlockProfileRate(pc.blockRate)
	}
	if pc.isMutexSelected() {
		_ = runtime.SetMutexProfileFraction(pc.mutexRate)
	}

	profileDestination := profileNilDest
	var heap_f, goroutine_f, threadcreate_f, block_f, mutex_f, cpu_f *os.File //trace_f *os.File
	var cpuData bytes.Buffer
	//traceData
	var err error
	var harvestNumber int64

	go func() {
		pc.ingestSwitch <- profileIngestPPROF
		err := <-pc.switchResult
		a.Debug("profiler: launching ingest switch", map[string]any{"err": err})
		if err != nil {
			a.Error("unable to switch to default PPROF ingest destination", map[string]any{
				"reason": err,
			})
		}
	}()

	reportBufferedProfileSamples := func(profileData *bytes.Buffer, eventType string, debug bool, audit io.Writer) {
		p, err := profile.ParseData(profileData.Bytes())
		if err != nil {
			a.Error("profiler: unable to parse profile data to inject/inspect span information", map[string]any{
				"event-type": eventType,
				"reason":     err.Error(),
			})
		} else {
			for _, sample := range p.Sample {
				var span_id, trace_id string
				if sample != nil {
					if len(sample.Label) > 0 {
						if s, ok := sample.Label["span_id"]; ok {
							span_id = s[0]
						}
						if s, ok := sample.Label["trace_id"]; ok {
							trace_id = s[0]
						}
					}
					if span_id != "" || trace_id != "" {
						var location string

						if len(sample.Location) > 0 {
							var locs []string
							for _, l := range sample.Location {
								if l != nil && l.Mapping != nil {
									locs = append(locs, l.Mapping.File)
								}
							}
							location = strings.Join(locs, ", ")
						}

						a.Debug("profiler: sample includes embedded span data", map[string]any{
							"event-type": eventType,
							"location":   location,
							"span_id":    span_id,
							"trace_id":   trace_id,
						})
					}
				}
			}
		}

		if profileDestination == profileIngestPPROF {
			pc.sendProfilePprofMethod(eventType, eventType, profileData, a)
			return
		}
		a.Error("profiler: non-PPROF report destination", nil)
	}

	closeLocalFiles := func() {
		auditLog(pc.auditFile, "closeLocalFiles called")
		if profileDestination == profileNilDest {
			// no action needed
		} else if profileDestination == profileLocalFile {
			_ = heap_f.Close()
			_ = goroutine_f.Close()
			_ = threadcreate_f.Close()
			_ = block_f.Close()
			_ = mutex_f.Close()
			if pc.isCPUSelected() {
				pprof.StopCPUProfile()
				_ = cpu_f.Close()
			}
		} else {
			// we're sending to an ingest endpoint of some sort
			if pc.isCPUSelected() {
				pprof.StopCPUProfile()
				reportBufferedProfileSamples(&cpuData, "cpu", false, pc.auditFile)
				cpuData.Reset()
			}
		}
		profileDestination = profileNilDest
	}
	defer closeLocalFiles()

	recheckConfig := time.NewTicker(100 * time.Millisecond)
	saveLocalProfileSample := func(ptype, etype string, bits ProfilingType) {
		var err error
		var f *os.File
		a.config.Logger.Debug(fmt.Sprintf("saveLocalProfileSample(%s)", ptype), nil)
		if f, err = os.CreateTemp(pc.outputDirectory, localProfileFileName(ptype)); err == nil {
			a.config.Logger.Debug(fmt.Sprintf("Created file %s", f.Name()), nil)
			pprof.Lookup(ptype).WriteTo(f, pc.outputDebug)
			a.config.Logger.Debug("Wrote data", nil)
			if err = f.Close(); err != nil {
				a.config.Logger.Debug("ERROR CLOSING", map[string]any{
					"error": err.Error(),
				})
				a.Error(fmt.Sprintf("error closing local output file for %s profile data", ptype), map[string]any{
					"event-type": etype,
					"reason":     err.Error(),
				})
			}
		} else {
			a.config.Logger.Debug("ERROR OPENING", map[string]any{
				"error": err.Error(),
			})
			a.Error(fmt.Sprintf("error opening local output file for %s profile data", ptype), map[string]any{
				"event-type": etype,
				"reason":     err.Error(),
			})
			pc.selected &= ^bits
		}
	}

	for {
		select {
		case <-recheckConfig.C:
			if pc.ableToSend() {
				// we have successfully obtained a connect payload, so we can stop checking.
				a.Debug("stopping timer", nil)
				recheckConfig.Stop()
			} else {
				a.Debug("checking for updates", nil)
				a.UpdateProfiler() // check to see if we have config data to get yet
				a.Debug("done checking for updates", nil)
			}

		// To prevent interthread contention without the need for mutexes, we use channels here
		// to let user threads request switching profile output destinations here and only this
		// monitor thread ever writes anything.
		//
		case newDestination := <-pc.ingestSwitch:
			switch newDestination {
			case profileIngestPPROF, profileNilDest:
				if profileDestination == profileLocalFile {
					closeLocalFiles()
				}
				if pc.isCPUSelected() {
					runtime.SetCPUProfileRate(pc.cpuSampleRateHz)
					if err = pprof.StartCPUProfile(&cpuData); err != nil {
						pc.switchResult <- err
						return
					}
				}
				profileDestination = newDestination
				pc.switchResult <- nil
			default:
				pc.switchResult <- fmt.Errorf("Invalid profile destination code %v", newDestination)
			}

		case newDirectory := <-pc.outputSwitch:
			var err error

			pc.outputDirectory = newDirectory
			closeLocalFiles()
			heap_f = nil
			goroutine_f = nil
			threadcreate_f = nil
			block_f = nil
			mutex_f = nil
			if pc.isCPUSelected() {
				if cpu_f, err = os.CreateTemp(newDirectory, localProfileFileName("cpu")); err != nil {
					pc.switchResult <- err
					return
				}
				runtime.SetCPUProfileRate(pc.cpuSampleRateHz)
				if err = pprof.StartCPUProfile(cpu_f); err != nil {
					pc.switchResult <- err
					return
				}
			}
			profileDestination = profileLocalFile
			pc.switchResult <- nil

		case <-pc.cpuReportTicker.C:
			if pc.isCPUSelected() {
				if profileDestination == profileNilDest {
					// nothing to do here
				} else {
					// shut down the profiler, let it report out
					pprof.StopCPUProfile()
					runtime.SetCPUProfileRate(pc.cpuSampleRateHz)
					if profileDestination == profileLocalFile {
						// cycle to a new destination file
						_ = cpu_f.Close()
						if cpu_f, err = os.CreateTemp(pc.outputDirectory, localProfileFileName("cpu")); err != nil {
							a.Error("error restarting CPU profiler", map[string]any{
								"event-type": "ProfileCPU",
								"filename":   fmt.Sprintf("cpu.pprof%v", harvestNumber),
								"operation":  "OpenFile",
								"reason":     err.Error(),
							})
							pc.selected &= ^ProfilingTypeCPU
						} else if err = pprof.StartCPUProfile(cpu_f); err != nil {
							a.Error("error restarting CPU profiler", map[string]any{
								"event-type": "ProfileCPU",
								"operation":  "StartCPUProfile",
								"reason":     err.Error(),
							})
							pc.selected &= ^ProfilingTypeCPU
						}
					} else {
						// report to ingest endpoint
						reportBufferedProfileSamples(&cpuData, "cpu", false, pc.auditFile)
						cpuData.Reset()
						if err = pprof.StartCPUProfile(&cpuData); err != nil {
							a.Error("error restarting CPU profiler", map[string]any{
								"event-type": "ProfileCPU",
								"operation":  "StartCPUProfile",
								"reason":     err.Error(),
							})
							pc.selected &= ^ProfilingTypeCPU
						}
					}
				}
				harvestNumber++
			}

		case <-pc.sampleTicker.C:
			if profileDestination == profileNilDest {
				continue
			}

			if profileDestination == profileLocalFile {
				if pc.isHeapSelected() {
					saveLocalProfileSample("heap", "ProfileHeap", ProfilingTypeHeap)
				}
				if pc.isGoroutineSelected() {
					saveLocalProfileSample("goroutine", "ProfileGoroutine", ProfilingTypeGoroutine)
				}
				if pc.isThreadCreateSelected() {
					saveLocalProfileSample("threadcreate", "ProfileThreadCreate", ProfilingTypeThreadCreate)
				}
				if pc.isBlockSelected() {
					saveLocalProfileSample("block", "ProfileBlock", ProfilingTypeBlock)
				}
				if pc.isMutexSelected() {
					saveLocalProfileSample("mutex", "ProfileMutex", ProfilingTypeMutex)
				}
				// The tracer writes to the file on its own, as does the cpu profiler,
				// so we don't need to do anything for them here.
			} else {
				// Otherwise, we need to process the profile data internally and report it out somewhere.
				reportProfileSample := func(profileName, eventType string, debug bool, audit io.Writer) {
					var data bytes.Buffer
					pprof.Lookup(profileName).WriteTo(&data, 0)
					if profileDestination == profileIngestPPROF {
						pc.sendProfilePprofMethod(profileName, eventType, &data, a)
						return
					}
					a.Error("profiler: non-PPROF destination", nil)
				}

				if pc.isHeapSelected() {
					reportProfileSample("heap", "ProfileHeap", false, pc.auditFile)
				}
				if pc.isGoroutineSelected() {
					reportProfileSample("goroutine", "ProfileGoroutine", false, pc.auditFile)
				}
				if pc.isThreadCreateSelected() {
					reportProfileSample("threadcreate", "ProfileThreadCreate", false, pc.auditFile)
				}
				if pc.isBlockSelected() {
					reportProfileSample("block", "ProfileBlock", false, pc.auditFile)
				}
				if pc.isMutexSelected() {
					reportProfileSample("mutex", "ProfileMutex", false, pc.auditFile)
				}
				harvestNumber++
			}
		case <-pc.done:
			// We were told to terminate our profile monitoring
			auditLog(pc.auditFile, "monitor stopped")
			a.Info("profiler stopped", nil)
			return
		case <-autoShutdown.C:
			auditLog(pc.auditFile, "monitor auto-stopped")
			a.ShutdownProfiler()
			a.Info("profiler automatically stopped due to configured duration", nil)
			return
		}
	}
}

func normalizeAttrNameFromSampleValueType(typeName, unitName string) string {
	return strings.Map(func(s rune) rune {
		if unicode.IsSpace(s) {
			return '_'
		}
		if unicode.IsLetter(s) {
			return s
		}
		if s == '_' {
			return s
		}
		return -1
	}, strings.ToLower(typeName+"_"+unitName))
}

func (pc *profilerConfig) sendProfilePprofMethod(profileName, eventType string, data *bytes.Buffer, app *app) {
	if !pc.ableToSend() {
		app.Error("profiler did not send sample data (endpoint not yet ready to receive)", map[string]any{
			"profile":       eventType,
			"payload.bytes": len(data.Bytes()),
		})
		return
	}

	pc.methodRpmCmd.Data = data.Bytes()
	app.Debug(fmt.Sprintf("Sending %s payload of %d bytes\n", eventType, len(pc.methodRpmCmd.Data)), nil)
	if profileName == "mutex" || profileName == "block" {
		pc.methodRpmCmd.MethodParams["profile_metadata"] = "category=" + profileName
	} else {
		delete(pc.methodRpmCmd.MethodParams, "profile_metadata")
	}

	resp := collectorRequest(pc.methodRpmCmd, pc.methodRpmControls)
	if resp.IsDisconnect() || resp.IsRestartException() {
		// TODO: handle shutdown condition
		app.Debug("shutdown event from pprof endpoint", nil)
		return
	}
	if resp.GetError() != nil {
		// TODO
		app.Error("profiler received error response from collector", map[string]any{
			"error":   resp.GetError().Error(),
			"profile": eventType,
		})
		return
	}
	app.Debug("pprof response", map[string]any{
		"statusCode": resp.statusCode,
		"body":       resp.body,
		"profile":    eventType,
	})
}

// ProfilerWrapCall wraps a function call that the APM Agent is instrumenting so that it will also be noticed
// by the CPU profiler if it's running. Specifically, this causes the Transaction's span ID and trace ID to be added to
// the profile sample data so that there will be an association between the profile data and the spans/traces in the New Relic UI.
// Currently, this association is supported for CPU and Goroutine profile types.
//
// To use this, pass the transaction which has been started for the function to be covered, and a function which accepts a
// context.Context value. This function should then itself call the code you wish to be covered.
//
// For example, if you have some instrumented code like the following:
//
//	txn := newrelic.FromContext(r.Context())
//	seg := txn.StartSegment("doStuff")
//	defer seg.End()
//	for i := range(1000) {
//	   DoInterestingThings(i)
//	}
//
// Then you can wrap this in a call to ProfilerWrapCall so that the profiler will see its span information by changing it to:
//
//	 txn := newrelic.FromContext(r.Context())
//	 newrelic.ProfilerWrapCall(txn, func(_ context.Context) {
//	    seg := txn.StartSegment("doStuff")
//	    defer seg.End()
//	    for i := range(1000) {
//	       DoInterestingThings(i)
//	    }
//	})
func ProfilerWrapCall(txn *Transaction, f func(context.Context)) {
	ProfilerWrapCallWithContext(txn, context.TODO(), f)
}

// ProfilerWrapCallWithContext is just like ProfilerWrapCall, except that it also accepts a context.Context value which it
// adds profile-specific span label data to and then passes this on to the called wrapper function, whereas ProfilerWrapCall
// creates a new context.Context value for that purpose. Use this one if you have an existing context value you need to pass on
// to the called function.
func ProfilerWrapCallWithContext(txn *Transaction, ctx context.Context, f func(context.Context)) {
	var labels pprof.LabelSet
	if txn != nil {
		md := txn.GetTraceMetadata()
		labels = pprof.Labels("span_id", md.SpanID, "trace_id", md.TraceID)
	}
	pprof.Do(ctx, labels, f)
}
