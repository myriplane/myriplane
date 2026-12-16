// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package etcd

import (
	"context"
	"fmt"
	"time"

	"github.com/myriplane/pkg/utils"

	etcdserverpb "go.etcd.io/etcd/api/v3/etcdserverpb"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// var service *utils.PeriodicService

// Timeouts for etcd dial and requests
const (
	// dialTimeout    = 5 * time.Second
	requestTimeout = 20 * time.Second
)

// // Interval for running the cleanup job
// const cleanupInterval = 6 * time.Hour

// // Endpoints in your etcd cluster
// var etcdEndpoints = []string{
// 	"https://etcd0:2379",
// 	"https://etcd1:2379",
// 	"https://etcd2:2379",
// }

// runCleanup encapsulates the steps needed to compact, defragment, and disarm alarms.
func runCleanup(cli *clientv3.Client, etcdEndpoints []string) error {
	// Prepare etcd client config
	// cfg := clientv3.Config{
	// 	Endpoints:   etcdEndpoints,
	// 	DialTimeout: dialTimeout,
	// 	// If using TLS, configure CertFile, KeyFile, CAFile, etc.:
	// 	// TLS: &tls.Config{ ... },
	// }

	// // Initialize the client
	// cli, err := clientv3.New(cfg)
	// if err != nil {
	// 	return fmt.Errorf("failed to create etcd client: %w", err)
	// }
	// defer cli.Close()

	// --------------------------------------------------------------------------
	// 1. Determine the current revision from all endpoints
	// --------------------------------------------------------------------------
	maxRevision, err := getMaxRevision(cli, etcdEndpoints)
	if err != nil {
		log.Errorf("Maintenance: failed to retrieve max revision from endpoints: %w", err)
		return fmt.Errorf("maintenance: failed to retrieve max revision from endpoints: %w", err)
	}
	if maxRevision == 0 {
		log.Errorf("Maintenance: no valid revision found across any endpoints")
		return fmt.Errorf("maintenance: no valid revision found across any endpoints")
	}
	log.Debugf("Maintenance: Found current etcd revision: %d", maxRevision)

	// --------------------------------------------------------------------------
	// 2. Compact the etcd database at that revision
	// --------------------------------------------------------------------------
	log.Debugf("Maintenance: Compacting etcd at revision %d ...", maxRevision)
	if err := compactEtcd(cli, maxRevision); err != nil {
		log.Errorf("Maintenance: Compaction failed: %v", err)
		return fmt.Errorf("maintenance: compaction failed: %w", err)
	}
	log.Debugf("Maintenance: Compaction finished.")

	// --------------------------------------------------------------------------
	// 3. Defragment the database on each endpoint
	// --------------------------------------------------------------------------
	log.Debugf("Maintenance: Defragmenting the etcd database on each endpoint...")
	if err := defragAllEndpoints(cli, etcdEndpoints); err != nil {
		log.Errorf("Maintenance: Defragmentation failed: %v", err)
		return fmt.Errorf("maintenance: defragmentation step encountered issues: %w", err)
	}
	log.Debugf("Maintenance: Defragmentation finished.")

	// --------------------------------------------------------------------------
	// 4. Disarm the 'NOSPACE' alarm (if present)
	// --------------------------------------------------------------------------
	if err := disarmNoSpaceAlarm(cli); err != nil {
		log.Errorf("Maintenance: Failed to disarm NOSPACE alarm: %v", err)
		return fmt.Errorf("maintenance: failed to disarm NOSPACE alarm: %w", err)
	}

	// --------------------------------------------------------------------------
	// 5. Check endpoint status again (post-cleanup)
	// --------------------------------------------------------------------------
	log.Debugf("Maintenance: Checking the etcd cluster status after cleanup ...")
	if err := printAllEndpointStatus(cli, etcdEndpoints); err != nil {
		return fmt.Errorf("failed to retrieve final endpoint status: %w", err)
	}
	log.Infof("Maintenance: Done. Etcd should now be writable again.")

	return nil
}

// getMaxRevision queries each endpoint for its current revision and returns the maximum found.
func getMaxRevision(cli *clientv3.Client, endpoints []string) (int64, error) {
	log.Debugf("Maintenance: Getting max revision from endpoints ...")
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()

	var maxRev int64
	var successCount int

	for _, ep := range endpoints {
		log.Debugf("Maintenance: Getting max revision from endpoint %s ...", ep)
		statusResp, err := cli.Status(ctx, ep)
		if err != nil {
			log.Printf("Maintenance: WARNING: Failed to get status from %s: %v", ep, err)
			continue
		}
		successCount++
		if statusResp.Header.Revision > maxRev {
			maxRev = statusResp.Header.Revision
		}
	}

	if successCount == 0 {
		log.Errorf("Maintenance: unable to get status from any endpoint")
		return 0, fmt.Errorf("maintenance: unable to get status from any endpoint")
	}

	return maxRev, nil
}

// compactEtcd issues a compaction request at a given revision.
func compactEtcd(cli *clientv3.Client, revision int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()

	_, err := cli.Compact(ctx, revision)
	return err
}

// defragAllEndpoints defragments each etcd endpoint individually.
func defragAllEndpoints(cli *clientv3.Client, endpoints []string) error {
	var errs []error

	for _, ep := range endpoints {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		_, err := cli.Defragment(ctx, ep)
		cancel()

		if err != nil {
			log.Warnf("Maintenance: Defragmentation failed on %s: %v", ep, err)
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		log.Errorf("Maintenance: one or more endpoints failed to defragment")
		return fmt.Errorf("maintenance: one or more endpoints failed to defragment")
	}
	return nil
}

// disarmNoSpaceAlarm checks if a NOSPACE alarm is active; if so, it disarms it.
func disarmNoSpaceAlarm(cli *clientv3.Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()

	alarmList, err := cli.AlarmList(ctx)
	if err != nil {
		return fmt.Errorf("failed to list alarms: %w", err)
	}

	var hasNoSpaceAlarm bool
	for _, a := range alarmList.Alarms {
		if a.Alarm == etcdserverpb.AlarmType_NOSPACE {
			hasNoSpaceAlarm = true
			break
		}
	}

	if hasNoSpaceAlarm {
		log.Infof("Maintenance: Disarming the NOSPACE alarm ...")
		member := &clientv3.AlarmMember{Alarm: etcdserverpb.AlarmType_NOSPACE}
		if _, err := cli.AlarmDisarm(ctx, member); err != nil {
			log.Errorf("Maintenance: failed to disarm NOSPACE alarm: %w", err)
			return fmt.Errorf("maintenance: failed to disarm NOSPACE alarm: %w", err)
		}
		log.Infof("Maintenance: NOSPACE alarm disarmed successfully.")
	} else {
		log.Infof("Maintenance: No NOSPACE alarm found; nothing to disarm.")
	}

	return nil
}

// printAllEndpointStatus retrieves and logs the status of each endpoint.
func printAllEndpointStatus(cli *clientv3.Client, endpoints []string) error {
	var errs []error

	for _, ep := range endpoints {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		statusResp, err := cli.Status(ctx, ep)
		cancel()

		if err != nil {
			log.Errorf("Maintenance: Failed to get status from %s: %v", ep, err)
			errs = append(errs, err)
			continue
		}

		log.Debugf("Maintenance: Endpoint: %s", ep)
		log.Debugf("  Version:  %s", statusResp.Version)
		log.Debugf("  DB Size:  %d", statusResp.DbSize)
		log.Debugf("  Leader:   %d", statusResp.Leader)
		log.Debugf("  Revision: %d", statusResp.Header.Revision)
	}

	if len(errs) > 0 && len(errs) == len(endpoints) {
		// If *all* endpoints failed, treat it as an error
		return fmt.Errorf("maintenance: unable to retrieve status from any endpoint")
	}
	return nil
}

// CheckEtcdHealth checks if the etcd cluster is healthy by verifying the presence
// of a leader and the absence of NOSPACE alarms.
func CheckEtcdHealth(cli *clientv3.Client) (bool, error) {
	endpoints := cli.Endpoints()
	var leaderID uint64

	// Try to get status from any endpoint to confirm connectivity and leadership
	for _, ep := range endpoints {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		statusResp, err := cli.Status(ctx, ep)
		cancel()
		if err == nil {
			leaderID = statusResp.Leader
			break
		}
		// If an endpoint fails, continue to the next one
	}

	// If no endpoint responded or no leader is found, the cluster is unhealthy
	if leaderID == 0 {
		return false, fmt.Errorf("no leader found or unable to connect to any endpoint")
	}

	// Check for active alarms
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	alarmListResp, err := cli.AlarmList(ctx)
	cancel()
	if err != nil {
		return false, fmt.Errorf("failed to list alarms: %w", err)
	}

	// Check for NOSPACE alarm, which prevents writes
	for _, alarm := range alarmListResp.Alarms {
		if alarm.Alarm == etcdserverpb.AlarmType_NOSPACE {
			return false, nil // Cluster is reachable but not fully operational
		}
	}

	return true, nil
}

func StartMaintenance(cli *clientv3.Client, endpoints []string, interval time.Duration) (service *utils.PeriodicService, err error) {

	runInner := func() error {
		if err := runCleanup(cli, endpoints); err != nil {
			log.Errorf("Maintenance: Periodic cleanup attempt failed: %v", err)
			return err
		}
		return nil
	}

	// Create the service (runs every 5 minutes)
	service = utils.NewPeriodicService("etcd-Maintenance", interval, log, runInner)

	// Start the service
	ctx := context.Background()
	if err := service.Start(ctx); err != nil {
		log.Fatalf("Maintenance: Failed to start service: %v", err)
	}
	return service, nil
}

func StopMaintenance(service *utils.PeriodicService) error {
	// ... later when shutting down ...
	if err := service.Stop(); err != nil {
		log.Errorf("Maintenance: Error stopping service: %v", err)
	}
	service = nil
	return nil
}
