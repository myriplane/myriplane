// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package session

import (
	"errors"
	"fmt"

	myrilog "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	storage "github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/utils"
)

const (
	SessionKey     = "session"
	errNoStore     = "no store provided"
	errNoId        = "no session id provided"
	errNoJWT       = "no jwt provided"
	errNoSessionID = "no session id provided"
	errNoClaims    = "no claims provided"
	errSerWrap_v   = "error serializing session: %v"
	errSesStore_v  = "error storing session: %v"
)

var log *myrilog.Sublogger

func init() {
	log = myrilog.GetSubLogger(SessionKey)
}

func NewSessionId() (string, error) {
	return utils.GenerateBase64RandomStringNoPadding(32)
}

func getSessionPath(sessionid string) string {
	return fmt.Sprintf("%s/%s", SessionKey, sessionid)
}

type ImmutableSession struct {
	sess *apiobjects.Session
}

func (is *ImmutableSession) UserId() string {
	return is.sess.UserId
}

func (is *ImmutableSession) SessionId() string {
	return is.sess.SessionId
}

// func (is *ImmutableSession) Token() string {
// 	return is.sess.Token
// }

func (is *ImmutableSession) Expires() int64 {
	return is.sess.Expires
}

func (is *ImmutableSession) Created() int64 {
	return is.sess.Created
}

// creates a new session, stores in the session store, and returns the session
// if storage is not successful, returns an error
// blocks until storage is complete
func NewSessionForRoot(store storage.Storage, sessionid string, jwt string, claims *Claims) (ret *ImmutableSession, err error) {
	// var id string
	// id, err = utils.GenerateBase64RandomStringNoPadding(32)
	// if err != nil {
	// 	return nil, fmt.Errorf("error generating session id: %v", err)
	// }
	if store == nil {
		log.Errorf(errNoStore)
		return nil, errors.New(errNoStore)
	}

	if sessionid == "" {
		log.Errorf(errNoSessionID)
		return nil, errors.New(errNoSessionID)
	}

	if jwt == "" {
		log.Errorf(errNoJWT)
		return nil, errors.New(errNoJWT)
	}

	if claims == nil {
		log.Errorf(errNoClaims)
		return nil, errors.New(errNoClaims)
	}
	sess := &apiobjects.Session{
		UserId:    "root",
		SessionId: sessionid,
		// Token:     jwt,
		Expires: claims.ExpiresAt.UnixNano(),
	}

	wrap := apiobjects.SerWrapSession(sess)
	err = wrap.Finalize()
	if err != nil {
		log.Errorf(errSerWrap_v, err)
		return nil, fmt.Errorf(errSerWrap_v, err)
	}

	err = store.PutObject(getSessionPath(sessionid), wrap)
	if err != nil {
		log.Errorf(errSesStore_v, err)
		return nil, fmt.Errorf(errSesStore_v, err)
	}
	ret = &ImmutableSession{sess: sess}
	return
}

func NewSessionForUser(store storage.Storage, userid string, sessionid string, jwt string, claims *Claims) (ret *ImmutableSession, err error) {
	if store == nil {
		log.Errorf(errNoStore)
		return nil, errors.New(errNoStore)
	}

	if sessionid == "" {
		log.Errorf(errNoSessionID)
		return nil, errors.New(errNoSessionID)
	}

	if jwt == "" {
		log.Errorf(errNoJWT)
		return nil, errors.New(errNoJWT)
	}

	if claims == nil {
		log.Errorf(errNoClaims)
		return nil, errors.New(errNoClaims)
	}
	sess := &apiobjects.Session{
		UserId:    userid,
		SessionId: sessionid,
		// Token:     jwt,
		Expires: claims.ExpiresAt.UnixNano(),
	}

	wrap := apiobjects.SerWrapSession(sess)
	err = wrap.Finalize()
	if err != nil {
		log.Errorf(errSesStore_v, err)
		return nil, fmt.Errorf(errSesStore_v, err)
	}

	err = store.PutObject(getSessionPath(sessionid), wrap)
	if err != nil {
		log.Errorf(errSesStore_v, err)
		return nil, fmt.Errorf(errSesStore_v, err)
	}
	ret = &ImmutableSession{sess: sess}
	return
}

func RemoveExpiredSessions(store storage.Storage) error {
	// err := store.MutateObjects(SessionKey+"/", func(m map[string]*storage.Unwrappable) error {
	// 	for k, v := range m {
	// 		err := v.Unwrap()
	// 		if err != nil {
	// 			log.Errorf("error unwrapping object (%s): %v", k, err)
	// 			continue
	// 		}
	// 		sess, ok := v.Obj().(*apiobjects.Session)
	// 		if !ok {
	// 			log.Errorf("error casting object to Session")
	// 			continue
	// 		}
	// 		if sess.Expires < time.Now().UnixNano() {
	// 			log.Debugf("deleting expired session: %s", k)
	// 			delete(m, k)
	// 		}
	// 	}
	// 	return nil
	// })
	// if err != nil {
	// 	log.Errorf("error removing expired sessions: %v", err)
	// }
	// return err
	return nil
}
