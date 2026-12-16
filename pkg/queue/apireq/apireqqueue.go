// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package apireq

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/utils"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// This package handles deferred responses to API requests
// When a complex or multi-step API request is made, the request is queued here.
// The request is immediately returned to the caller as PENDING with uuid, but the response is not yet available.
// The request is stored in storage as uuid / PENDING.
// Any caller which checks on the request will get a response of whatever the status is in storage.
// Any instance of myriplane can handle this response (as it is simply what is in storage).
// However, the actual works of doing the request is only handled by the myrplane instance which received the request.
// When a request is complete (failed or successful), the response is stored in storage as SUCCESS OR FAILED.
// Eventually old responses will be removed from storage (after some period of time such as a few hours).
// We can revisit this architecture later to make it more robust / scalable.

// whatever must be done to complete the request
// is passed as a function. This is the signature of the function
type RequestFunc func(uuid string) (data string, err error)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("APIQUE", "API Deferred Request Queue")
}

const (
	PENDING uint32 = iota
	SUCCESS
	SUCCESS_WITH_ERRORS // the request completed successfully, but there were errors nonetheless
	FAILED
	// EXPIRED is a special status for a failure where the request was removed from cache (hence losing its RequestFunc)
	// before it was executed
	EXPIRED
)

const (
	// how often to run the cleaner thread
	DEFAULT_CLEANER_INTERVAL = 30 * time.Minute
	// how long to keep a response in memory
	DEFAULT_CACHE_EXPIRATION = 1 * time.Hour
	// how long to keep an ApiRequest in storage
	DEFAULT_LIFETIME_API_REQ = 48 * time.Hour
)

// type ApiReqStoredState struct {
// 	Uuid      string
// 	ErrorInfo string `json:"error_info"`
// }

// just a wrapper for the response about a ApiRequest
// which passes back the status coming out of storage
// or an error if it can't be found or some other problem occurs
type ApiResponse struct {
	// defined by protobuf
	Status *apiobjects.ApiReqStatus `json:"status"`
	// filled in if an error occurs during processing the request
	ErrInfo string `json:"error"`
	// a Transcript adapter pointing to the Status transcript
	trAdapter *apiobjects.TranscriptAdapter

	// a pointer to the data object if it is a protobuf message that we could automatically unmarshal
	DataObj proto.Message
}

func (r *ApiResponse) Transcript() *apiobjects.TranscriptAdapter {
	if r.trAdapter == nil {
		if r.Status == nil {
			r.trAdapter = apiobjects.NewTranscript()
		} else {
			if r.Status.Transcript == nil {
				r.trAdapter = apiobjects.NewTranscript()
				r.Status.Transcript = r.trAdapter.Transcript()
			} else {
				r.trAdapter = apiobjects.TranscriptAttach(r.Status.Transcript)
			}
		}
	}
	return r.trAdapter
}

// Convenience function to get the UUID from the ApiResponse
func (r *ApiResponse) GetUuid() string {
	return r.Status.Uuid
}

// the ApiRequest is the actual request action
// and this is held in an im-memory cache
type ApiRequest struct {
	// UUID corresponding to an ApiReqStatus in storage
	Uuid string
	// the actual request - usually a function closure
	Request  RequestFunc
	Response *ApiResponse
}

type ApiRequestQueue struct {
	// !!!!!!!!!!!!!
	// TODO: any caching must also monitor the databse for changes to the API request
	// that may come from another myriplane instance.

	// if a request was made by this instance, its automatically stored here and also placed in storage
	reqCache *utils.InMemCacheStoppable
	// the response cache is used hold responses that would otherwise have to be
	// looked up _again_ in the database.
	respCache *utils.InMemCacheStoppable
	storage   common.Storage
	runner    *utils.DeferredRunner
	// the path in storage used to store each queue entry
	keypath      string
	opts         *ApiQueueOpts
	cleanTicker  *time.Ticker
	shutdownchan chan struct{}
	donechan     chan struct{}
}

var globalRequestQueue *ApiRequestQueue

type ApiQueueOpts struct {
	CleanerInterval time.Duration
	CacheExpiration time.Duration
	LifetimeApiReq  time.Duration
}

func (q *ApiRequestQueue) ClearCache() {
	q.reqCache.Flush()
	q.respCache.Flush()
}

type ApiQueueOptsFunc func(opts *ApiQueueOpts)

func WithCleanerInterval(d time.Duration) ApiQueueOptsFunc {
	return func(opts *ApiQueueOpts) {
		opts.CleanerInterval = d
	}
}
func WithCacheExpiration(d time.Duration) ApiQueueOptsFunc {
	return func(opts *ApiQueueOpts) {
		opts.CacheExpiration = d
	}
}
func WithLifetimeApiReq(d time.Duration) ApiQueueOptsFunc {
	return func(opts *ApiQueueOpts) {
		opts.LifetimeApiReq = d
	}
}

func resetForTest() {
	globalRequestQueue = nil
}

func InitAPIQueue(keypath string, queuesize int, strg common.Storage, opts ...ApiQueueOptsFunc) {
	if globalRequestQueue == nil {
		globalRequestQueue = &ApiRequestQueue{
			keypath:      keypath,
			storage:      strg,
			reqCache:     utils.NewInMemCacheStoppable().Start(),
			respCache:    utils.NewInMemCacheStoppable().Start(),
			runner:       utils.NewDeferredRunner("apirequestqueue", queuesize),
			shutdownchan: make(chan struct{}),
			donechan:     make(chan struct{}),
			opts: &ApiQueueOpts{
				CleanerInterval: DEFAULT_CLEANER_INTERVAL,
				CacheExpiration: DEFAULT_CACHE_EXPIRATION,
				LifetimeApiReq:  DEFAULT_LIFETIME_API_REQ,
			},
		}
	} else {
		panic("API queue already initialized")
	}
	for _, opt := range opts {
		opt(globalRequestQueue.opts)
	}
	globalRequestQueue.runner.Start()
	globalRequestQueue.cleanTicker = time.NewTicker(globalRequestQueue.opts.CleanerInterval)
	go globalRequestQueue.cleaner()
}

func GetAPIQueue() *ApiRequestQueue {
	if globalRequestQueue == nil {
		panic("API queue not initialized")
	}
	return globalRequestQueue
}

func (q *ApiRequestQueue) innerRun(uuid string) (err error) {
	log.Debugf("innerRun called for %s", uuid)
	r, ok := q.reqCache.Get(uuid)
	if !ok {
		return fmt.Errorf("API request not longer in cache")
	}
	req := r.(*ApiRequest)
	if req.Response == nil {
		return fmt.Errorf("API request found but Request is nil")
	}
	if req.Response.Status.Status != PENDING {
		if len(req.Response.Status.ErrorInfo) > 0 {
			return fmt.Errorf("%v", req.Response.Status.ErrorInfo)
		} else {
			return fmt.Errorf("API request found but Status is !PENDING")
		}
	}
	if req.Request != nil {
		dat, err := req.Request(uuid)
		req.Response.Status.Completed = time.Now().UnixNano()
		log.Debugf("innerRun returning for %s - %s, %v", uuid, dat, err)
		if err != nil {
			req.Response.Status.Status = FAILED
			req.Response.Status.ErrorInfo = []string{err.Error()}
		} else {
			req.Response.Status.Data = dat
		}
		go func() {
			// update the status in storage - but we can do it in the background
			var stat []byte
			stat, err = proto.Marshal(req.Response.Status)
			err = q.storage.Put(q.storage.Join(q.keypath, uuid), stat)
			if err != nil {
				log.Errorf("innerRun error putting object for API request (%s): %v", uuid, err)
			}
		}()
	} else {
		log.Debugf("innerRun returning for %s - no request func. ok.", uuid)
	}
	return err
}

func (resp *ApiResponse) GetStatus() *apiobjects.ApiReqStatus {
	return resp.Status
}

func (resp *ApiResponse) Errorf(format string, args ...interface{}) {
	if resp != nil {
		resp.Transcript().Errorf(format, args...)
	}
}

func (resp *ApiResponse) Printf(format string, args ...interface{}) {
	if resp != nil {
		resp.Transcript().Printf(format, args...)
	}
}

func (resp *ApiResponse) Debugf(format string, args ...interface{}) {
	if resp != nil {
		resp.Transcript().Debugf(format, args...)
	}
}

func (resp *ApiResponse) Debug2f(format string, args ...interface{}) {
	if resp != nil {
		resp.Transcript().Debug2f(format, args...)
	}
}

func (resp *ApiResponse) SetDebugLevel(level int) {
	if resp != nil {
		resp.Transcript().SetDebugLevel(level)
	}
}

func (resp *ApiResponse) DebugLevel() int {
	if resp != nil {
		return resp.Transcript().DebugLevel()
	}
	return 0
}

// NewApiRequest creates a new API request and queues it.
// 'tokenid' is the unique identifier of the caller who made the request
// the function will return an ApiResponse which will be ran and completed by the ApiRequestQueue
// the ApiResponse has a UUID which uniquely identifies the request
func (q *ApiRequestQueue) NewApiRequest(request RequestFunc, tokenid string) (resp *ApiResponse, err error) {
	st := &apiobjects.ApiReqStatus{
		Uuid:      uuid.New().String(),
		Submitted: time.Now().UnixNano(),
		Status:    uint32(PENDING),
		Tokenid:   tokenid,
	}
	var dat []byte
	dat, err = proto.Marshal(st)
	if err != nil {
		err = fmt.Errorf("error marshalling protobuf: %v", err)
		return
	}
	err = q.storage.Put(q.storage.Join(q.keypath, st.Uuid), dat)
	if err != nil {
		err = fmt.Errorf("error putting object in storage cache: %v", err)
		return
	}
	resp = &ApiResponse{
		Status: st,
	}
	req := &ApiRequest{
		Uuid:     st.Uuid,
		Request:  request,
		Response: resp,
	}
	q.reqCache.Set(st.Uuid, req)
	// queue into the runner
	if req.Request != nil {
		q.runner.Run(st.Uuid, utils.RunOnceFuncWithId(q.innerRun), func(uuid string, err error) {
			if err != nil {
				log.Errorf("error running API request (%s - queued from NewApiRequest): %v", uuid, err)
				_ = q.CompleteApiRequest(uuid, uint32(FAILED), err.Error(), "", nil)
			} else {
				_ = q.CompleteApiRequest(uuid, uint32(SUCCESS), "", "", nil)
			}
		})
	}
	return resp, nil
}

func (resp *ApiResponse) AddError(errinfo string) {
	if resp.Status.ErrorInfo == nil {
		resp.Status.ErrorInfo = make([]string, 0, 1)
	}
	resp.Status.ErrorInfo = append(resp.Status.ErrorInfo, errinfo)
}

func (q *ApiRequestQueue) AddErrorsToRequest(uuid string, errinfo ...string) (err error) {
	var req *ApiRequest
	re, ok := q.reqCache.Get(uuid)
	if ok {
		if req, ok = re.(*ApiRequest); !ok {
			log.Errorf("API request found but could not be cast to ApiRequest (%s)", uuid)
			req = nil
		}
	}
	err = q.storage.MutateValue(q.storage.Join(q.keypath, uuid), func(k string, oldv []byte) (newv []byte, dodelete bool, innererr error) {
		var st apiobjects.ApiReqStatus
		innererr = proto.Unmarshal(oldv, &st)
		if innererr != nil {
			return nil, false, fmt.Errorf("error unmarshalling API storage queue (%s): %v", uuid, innererr)
		}
		if req == nil {
			req = &ApiRequest{
				Uuid:     st.Uuid,
				Request:  nil,
				Response: &ApiResponse{Status: &st},
			}
		}
		q.reqCache.Set(st.Uuid, req)
		if len(errinfo) > 0 {
			if req.Response.Status.ErrorInfo == nil {
				req.Response.Status.ErrorInfo = make([]string, 0, len(errinfo))
			}
			req.Response.Status.ErrorInfo = append(req.Response.Status.ErrorInfo, errinfo...)
		}
		newv, innererr = proto.Marshal(req.Response.Status)
		if innererr != nil {
			return nil, false, fmt.Errorf("error marshalling protobuf: %v", innererr)
		}
		return newv, false, nil
	})
	return
}

func (q *ApiRequestQueue) CompleteApiRequest(uuid string, status uint32, errinfo string, data string, dataobj proto.Message) (err error) {
	log.Debugf("CompleteApiRequest called for %s", uuid)
	var req *ApiRequest
	re, ok := q.reqCache.Get(uuid)
	if ok {
		if req, ok = re.(*ApiRequest); !ok {
			log.Errorf("API request found but could not be cast to ApiRequest (%s)", uuid)
			req = nil
		}
	}
	err = q.storage.MutateValue(q.storage.Join(q.keypath, uuid), func(k string, oldv []byte) (newv []byte, dodelete bool, innererr error) {
		var st apiobjects.ApiReqStatus
		innererr = proto.Unmarshal(oldv, &st)
		if innererr != nil {
			return nil, false, fmt.Errorf("error unmarshalling API storage queue (%s): %v", uuid, innererr)
		}
		if req == nil {
			req = &ApiRequest{
				Uuid:     st.Uuid,
				Request:  nil,
				Response: &ApiResponse{Status: &st},
			}
		}
		q.reqCache.Set(st.Uuid, req)
		if dataobj != nil {
			anyproto, errAny := anypb.New(dataobj)
			if errAny != nil {
				log.Errorf("error marshalling protobuf as an 'any': %v", errAny)
				return nil, false, fmt.Errorf("error marshalling protobuf as an 'any': %v", errAny)
			}
			req.Response.Status.DataObj = anyproto
			req.Response.DataObj = dataobj
		} else {
			log.Debugf("no data object found for UUID %s", uuid)
		}
		req.Response.Status.Status = status
		if len(errinfo) > 0 {
			if req.Response.Status.ErrorInfo == nil {
				req.Response.Status.ErrorInfo = make([]string, 0, 1)
			}
			req.Response.Status.ErrorInfo = append(req.Response.Status.ErrorInfo, errinfo)
		}
		req.Response.Status.Completed = time.Now().UnixNano()
		if len(data) > 0 {
			req.Response.Status.Data = data
		}
		newv, innererr = proto.Marshal(req.Response.Status)
		if innererr != nil {
			return nil, false, fmt.Errorf("error marshalling protobuf: %v", innererr)
		}
		return newv, false, nil
	})
	// req.Response.Status.Status = status
	// req.Response.Status.ErrorInfo = errinfo
	// req.Response.Status.Completed = time.Now().UnixNano()
	// if len(data) > 0 {
	// 	req.Response.Status.Data = data
	// }

	// err = q.storage.Put(q.storage.Join(q.keypath, uuid), dat)
	// if err != nil {
	// 	err = fmt.Errorf("error putting object: %v", err)
	// 	return
	// }
	return
}

// func (q *ApiRequestQueue) CompleteApiRequest(uuid string, status uint32, errinfo string, data string) (err error) {
// 	var req *ApiRequest
// 	re, ok := q.cache.Get(uuid)
// 	if !ok {
// 		// lookup in storage
// 		var dat []byte
// 		dat, err = q.storage.Get(q.storage.Join(q.keypath, uuid))
// 		if err != nil {
// 			err = fmt.Errorf("error getting API - not in queue (%s): %v", uuid, err)
// 			return
// 		}
// 		var st apiobjects.ApiReqStatus
// 		err = proto.Unmarshal(dat, &st)
// 		if err != nil {
// 			err = fmt.Errorf("error unmarshalling API storage queue (%s): %v", uuid, err)
// 			return
// 		}
// 		req = &ApiRequest{
// 			Uuid:     st.Uuid,
// 			Request:  nil,
// 			Response: &ApiResponse{Status: &st},
// 		}
// 		q.cache.Set(st.Uuid, req)
// 	} else {
// 		if req, ok = re.(*ApiRequest); !ok {
// 			err = fmt.Errorf("API request found but could not be cast to ApiRequest (%s)", uuid)
// 			return
// 		}
// 	}
// 	req.Response.Status.Status = status
// 	req.Response.Status.ErrorInfo = errinfo
// 	req.Response.Status.Completed = time.Now().UnixNano()
// 	if len(data) > 0 {
// 		req.Response.Status.Data = data
// 	}
// 	var dat []byte
// 	dat, err = proto.Marshal(req.Response.Status)
// 	if err != nil {
// 		err = fmt.Errorf("error marshalling protobuf: %v", err)
// 		return
// 	}
// 	err = q.storage.Put(q.storage.Join(q.keypath, uuid), dat)
// 	if err != nil {
// 		err = fmt.Errorf("error putting object: %v", err)
// 		return
// 	}
// 	return nil
// }

// // one or more of these are ran as go threads
// // this monitors the queue and runs the requests
// // upon success or failure, it places a response into storage
// func (q *ApiRequestQueue) apiRequestExecutor() {

// }

func ShutdownAPIQueue() {
	globalRequestQueue.runner.Shutdown(func() {
		log.Infof("API queue runner shutdown")
	})
}

// eventually response statuses  will be removed from storage
// this thread does the removal
func (q *ApiRequestQueue) cleaner() {
	for {
		log.Debugf("API queue cleaner - top")
		select {
		case <-q.shutdownchan:
			log.Infof("API queue cleaner shutting down")
			q.cleanTicker.Stop()
			close(q.donechan)
			return
		case <-q.cleanTicker.C:
			log.Debugf("cleaner ticker fired")
			reqs, err := q.storage.GetAll(q.keypath)
			if err != nil {
				log.Errorf("error getting API queue: %v", err)
				continue
			}
			for k, req := range reqs {
				s := strings.Split(k, "/")
				if len(s) != 2 {
					log.Errorf("cleaner(): error parsing key: %s", k)
					continue
				}
				uuid := s[1]
				log.Debugf("cleaner(): checking API queue entry: %s (max age: %v)", uuid, q.opts.LifetimeApiReq)
				// unmarshal the request
				var st apiobjects.ApiReqStatus
				err = proto.Unmarshal(req, &st)
				if err != nil {
					log.Errorf("error unmarshalling API queue: %v", err)
					continue
				}
				if time.Since(time.Unix(0, st.Submitted)) > q.opts.LifetimeApiReq {
					log.Debugf("cleaner(): deleting API queue entry (LifetimeApiReq): %s", uuid)
					q.reqCache.Del(uuid)
					err = q.storage.Delete(q.storage.Join(q.keypath, uuid))
					if err != nil {
						log.Errorf("error deleting API queue: %v", err)
					} else {
						log.Debugf("deleted API queue entry: %s", uuid)
					}
					continue
				}
				if time.Since(time.Unix(0, st.Submitted)) > q.opts.CacheExpiration {
					log.Debugf("cleaner(): deleting API queue entry (CacheExpiration): %s", uuid)
					q.reqCache.Del(uuid)
					err = q.storage.Delete(q.storage.Join(q.keypath, uuid))
					if err != nil {
						log.Errorf("error deleting API queue (%s): %v", uuid, err)
					} else {
						log.Debugf("deleted API queue entry: %s", uuid)
					}
				}
			} // end for uuid, req
		}
	}
}

// !!!!!!!!!!!!!
// TODO: any caching must also monitor the databse for changes to the API request
// that may come from another myriplane instance.

func (q *ApiRequestQueue) GetResponse(uuid string) (res *ApiResponse, err error) {
	// Build the storage key using the keypath and UUID
	key := q.storage.Join(q.keypath, uuid)
	// check cache
	re, ok := q.reqCache.Get(uuid)
	if ok {
		var req *ApiRequest
		if req, ok = re.(*ApiRequest); !ok {
			return nil, fmt.Errorf("API request found but could not be cast to ApiRequest (%s)", uuid)
		}
		res = req.Response
		return
	} else {
		// Retrieve the data from storage
		var data []byte
		data, err = q.storage.Get(key)
		if err != nil {
			return nil, fmt.Errorf("error retrieving API response for UUID %s: %v", uuid, err)
		}

		if data == nil {
			return nil, nil
		}

		// Unmarshal the data into an ApiReqStatus object
		var status apiobjects.ApiReqStatus
		err = proto.Unmarshal(data, &status)
		if err != nil {
			return nil, fmt.Errorf("error unmarshalling API response for UUID %s: %v", uuid, err)
		}
		// Create an ApiResponse with the retrieved status
		res = &ApiResponse{
			Status: &status,
		}

		if status.DataObj != nil {
			var obj proto.Message
			obj, _, err = utils.CreateGoTypeFromProtoAny(status.DataObj)
			if err != nil {
				log.Errorf("error unmarshalling API response for UUID %s: %v", uuid, err)
				return nil, fmt.Errorf("error unmarshalling API response for UUID %s: %v", uuid, err)
			}
			if obj == nil {
				log.Errorf("go type not created for UUID %s", uuid)
			}
			res.DataObj = obj
		} else {
			log.Debugf("no data object found for UUID %s", uuid)
		}

		return
	}
}

// this is like GetResponse but always returns a response - if no response exists for the given UUID, it will create a dummy one
func (q *ApiRequestQueue) GetResponseAlways(uuid string) (res *ApiResponse) {
	// Build the storage key using the keypath and UUID
	key := q.storage.Join(q.keypath, uuid)
	// check cache
	re, ok := q.reqCache.Get(uuid)
	if ok {
		var req *ApiRequest
		if req, ok = re.(*ApiRequest); !ok {
			log.Errorf("API request found but could not be cast to ApiRequest (%s)", uuid)
			return &ApiResponse{}
		}
		res = req.Response
		return
	} else {
		// Retrieve the data from storage
		var err error
		var data []byte
		data, err = q.storage.Get(key)
		if err != nil {
			log.Errorf("error retrieving API response for UUID %s: %v", uuid, err)
			return &ApiResponse{}
		}

		if data == nil {
			return &ApiResponse{}
		}

		// Unmarshal the data into an ApiReqStatus object
		var status apiobjects.ApiReqStatus
		err = proto.Unmarshal(data, &status)
		if err != nil {
			log.Errorf("error unmarshalling API response for UUID %s: %v", uuid, err)
			return &ApiResponse{}
		}
		// Create an ApiResponse with the retrieved status
		res = &ApiResponse{
			Status: &status,
		}

		if status.DataObj != nil {
			var obj proto.Message
			obj, status.DataObj, err = utils.CreateGoTypeFromProtoAny(status.DataObj)
			if err != nil {
				log.Errorf("error unmarshalling API response for UUID %s: %v", uuid, err)
				return &ApiResponse{}
			}
			res.DataObj = obj
		} else {
			log.Debugf("no data object found for UUID %s", uuid)
		}

		return
	}
}
