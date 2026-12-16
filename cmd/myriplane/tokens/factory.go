// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tokens

import (
	"fmt"
	"sync"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/server/authware"
	storecommon "github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/utils"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("JWTFAC", "JWT Factory")
}

type JWTFactory struct {
	// keys            [][]byte
	// keyIndex             int // unused
	mu            sync.RWMutex
	numKeys       int
	keyDuration   time.Duration
	tokenDuration time.Duration
	// lastKeyUpdate        time.Time // unused
	storage              storecommon.Storage
	keyStorePrefix       string
	userTokenStorePrefix string
	cacheKeys            map[string]*apiobjects.StoredTokenKey
	latestCachedKey      *apiobjects.StoredTokenKey
	keys                 jwt.VerificationKeySet
	DebugLevel           int
}

type JWTFactoryOpts struct {
	TokenDuration time.Duration
}

func NewJWTFactoryOpts() *JWTFactoryOpts {
	return &JWTFactoryOpts{
		TokenDuration: time.Hour * 24,
	}
}

func OptionFactoryTokenDuration(d time.Duration) func(*JWTFactoryOpts) {
	return func(o *JWTFactoryOpts) {
		o.TokenDuration = d
	}
}

// NewJWTFactory initializes a new JWTFactory with N keys and key rotation every Y minutes.
func NewJWTFactory(numKeys int, keyDuration time.Duration, keystoreprefix string, userTokenStorePrefix string, storage storecommon.Storage, opts ...func(*JWTFactoryOpts)) *JWTFactory {
	factory := &JWTFactory{
		keyStorePrefix:       keystoreprefix,
		userTokenStorePrefix: userTokenStorePrefix,
		// in memory cache of the keys
		// keys:        make([][]byte, numKeys),
		numKeys:     numKeys,
		keyDuration: keyDuration,
		storage:     storage,
	}
	finalopts := NewJWTFactoryOpts()
	for _, o := range opts {
		o(finalopts)
	}
	factory.tokenDuration = finalopts.TokenDuration
	return factory
}

// TokenDuration returns the configured lifetime for Myriplane-issued session JWTs (see
// GenClaimsForUser / issue-token paths). Use the same value when synthesizing
// RegisteredClaims for external IdP validation so exp is aligned with internal tokens.
func (f *JWTFactory) TokenDuration() time.Duration {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.tokenDuration
}

// func (f *JWTFactory) serviceWorker() {
// 	for {
// 		//		timeout for key duration
// 		//		time.Sleep(1 * time.Minute)
// 		f.rotateKeys()
// 	}
// }

func (f *JWTFactory) LoadAllKeys() (err error) {
	var totalkeys int
	log.Debugf("got LoadAllKeys()")
	newcache := make(map[string]*apiobjects.StoredTokenKey)
	keyset := jwt.VerificationKeySet{}
	var latestkey *apiobjects.StoredTokenKey
	m, err2 := f.storage.GetObjects(f.keyStorePrefix)
	if err2 != nil {
		err = fmt.Errorf("failed to get token keys: %v", err2)
		return
	}
	for k, v := range m {
		tokenkey, ok := v.(*apiobjects.StoredTokenKey)
		if !ok {
			log.Errorf("error casting object to TokenKey")
			continue
		}
		if tokenkey.Expires < time.Now().Unix() {
			log.Debugf("see expired key, ignoring: %s", k)
			//			delete(m, k)
		} else {
			newcache[k] = tokenkey
			if latestkey == nil {
				latestkey = tokenkey
			}
			keyset.Keys = append(keyset.Keys, []byte(tokenkey.Key))
			log.Debugf("loaded key: %s", k)
			totalkeys++
		}
	}

	if err != nil {
		log.Errorf("error rotating token keys: %v", err)
	}
	// at this point we have successfully stored the keys in the
	// the database. So now we will update our in-memory stuff:
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = keyset
	f.cacheKeys = newcache
	if latestkey != nil {
		f.latestCachedKey = latestkey
	}
	return
}

func (f *JWTFactory) DeleteAllKeys() (err error) {
	return f.storage.DeleteAll(f.keyStorePrefix)
}

// rotateKeys looks for expired keys and create new ones as necessary.
func (f *JWTFactory) RotateKeys() {

	var totalkeys int
	log.Debugf("got RotateKeys()")
	newcache := make(map[string]*apiobjects.StoredTokenKey)
	keyset := jwt.VerificationKeySet{}
	var latestkey *apiobjects.StoredTokenKey
	log.Debugf("doing MutateCollection(%s)", f.keyStorePrefix)
	err := f.storage.MutateCollection(f.keyStorePrefix, func(m map[string]*storecommon.Unwrappable) error {
		totalkeys = len(m)
		for k, v := range m {
			log.Debugf(" mutator() key: %s", k)
			err := v.Unwrap()
			if err != nil {
				log.Errorf("error unwrapping object (%s): %v", k, err)
				continue
			}
			tokenkey, ok := v.Obj().(*apiobjects.StoredTokenKey)
			if !ok {
				log.Errorf("error casting object to TokenKey")
				continue
			}
			if tokenkey.Expires < time.Now().Unix() {
				log.Debugf("deleting expired key: %s", k)
				delete(m, k)
				totalkeys--
			} else {
				newcache[k] = tokenkey
				// 	// if latestkey == nil {
				latestkey = tokenkey
				// 	// }
				keyset.Keys = append(keyset.Keys, []byte(tokenkey.Key))
				log.Debugf("loaded key: %s", k)
				// 	totalkeys++
			}
			if totalkeys > f.numKeys {
				log.Warnf("total keys (%d) >= numKeys (%d), deleting a key", totalkeys, f.numKeys)
				delete(m, k)
				totalkeys--
			}
		}
		for totalkeys < f.numKeys {
			newrand, err := utils.GenerateBase64RandomStringNoPadding(64)
			if err != nil {
				log.Errorf("error generating new key: %v", err)
				break
			}
			expires := time.Now().Add(f.keyDuration)
			newk := &apiobjects.StoredTokenKey{
				Key:     newrand,
				Expires: expires.Unix(),
			}
			log.Debugf("adding new token key (expires %s): %s", expires.Format(time.RFC1123), newrand)
			latestkey = newk
			m[newrand] = storecommon.NewUnwrappableFromObj(apiobjects.SerWrapTokenKey(newk))
			keyset.Keys = append(keyset.Keys, []byte(newrand))
			newcache[newrand] = newk
			latestkey = newk
			totalkeys++
		}
		// also update cache of key so we dont need to hit storage every time
		return nil
	}, storecommon.OptionDebuglevel(f.DebugLevel))
	if err != nil {
		log.Errorf("error rotating token keys: %v %s", err, log.Loc(log.StackLevel(1)))
	}
	// at this point we have successfully stored the keys in the
	// the database. So now we will update our in-memory stuff:
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = keyset
	f.cacheKeys = newcache
	if latestkey != nil {
		f.latestCachedKey = latestkey
	}
}

// this generates a new token for the handed in root user (of which there should only be one for myriplane)
// for the time being it also creates a Session as well, since Session and Token are currently 1:1
func (f *JWTFactory) GenerateNewTokenForRoot(rootuserkey string, ip string) (token string, tokenid string, err error) {

	storeopts := make([]func(*storecommon.StoreOpts), 0)
	if f.DebugLevel > 0 {
		storeopts = append(storeopts, storecommon.OptionDebuglevel(f.DebugLevel))
	}
	storeopts = append(storeopts, storecommon.OptionAlwaysSetVal())
	storeopts = append(storeopts, storecommon.OptionOrCreate())

	tokenid = uuid.New().String()

	// rootwrap := apiobjects.SerWrapRootUser(rootuser)
	// rootwrap.UpdateLastTokenVersion()
	var tokenversion int64
	err = f.storage.MutateObject(rootuserkey, func(k string, obj *storecommon.Unwrappable) (error, bool) {
		err = obj.Unwrap()
		if err != nil {
			return err, false
		}
		var ok bool
		var rootuser *apiobjects.RootUser
		if obj.Obj() != nil {
			rootuser, ok = obj.Obj().(*apiobjects.RootUser)
			if !ok {
				return fmt.Errorf("error casting root user"), false
			}
		} else {
			rootuser = &apiobjects.RootUser{}
		}
		rootwrap := apiobjects.SerWrapRootUser(rootuser)
		rootwrap.UpdateLastTokenVersion()
		tokenversion = rootwrap.GetLastGoodTokenVersion()
		_ = obj.Rewrap(rootwrap)
		return nil, false
	}, storeopts...)

	// make the session - its not committed
	sess := apiobjects.NewSessionForRoot()
	sess.AddToken(tokenid)

	// need to commit both token and session - and only commit them together

	// make a MutateObjects(obj...)

	if err != nil {
		log.Errorf("Root user token not updated. MutateObject failed: %v", err)
		err = fmt.Errorf("token not updated. MutateObject failed: %w", err)
		return
	} else {
		log.Debugf("Root user token incremented")
	}

	if len(ip) == 0 {
		ip = "unknown"
	}

	claims := authware.GenClaimsForRoot(tokenid, tokenversion, f.tokenDuration, sess, ip)

	tok := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)

	f.mu.RLock()
	usekey := f.latestCachedKey
	f.mu.RUnlock()
	if usekey == nil {
		log.Errorf("lastCachedKey is nil")
		err = fmt.Errorf("lastCachedKey is nil")
	} else {
		token, err = tok.SignedString([]byte(usekey.Key))
	}

	return
}

// func (f *JWTFactory) VerifyTokenForRoot(token string) (err error) {
// 	_, err = f.ValidateToken(token)
// 	return
// }

// CreateToken creates a JWT token using the latest key.
func (f *JWTFactory) CreateToken(userin *apiobjects.User) (token string, tokenid string, err error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	// storeopts := make([]func(*storecommon.StoreOpts), 0)
	// if f.DebugLevel > 0 {
	// 	storeopts = append(storeopts, storecommon.OptionDebuglevel(f.DebugLevel))
	// }
	// storeopts = append(storeopts, storecommon.OptionAlwaysSetVal())
	// storeopts = append(storeopts, storecommon.OptionOrCreate())

	tokenid = uuid.New().String()

	// update this user's token version
	// var tokenversion int64
	// err = f.storage.MutateObject(f.userTokenStorePrefix+"/"+username, func(k string, obj *storecommon.Unwrappable) (error, bool) {
	// 	err = obj.Unwrap()
	// 	if err != nil {
	// 		return err, false
	// 	}
	// 	var ok bool
	// 	var rootuser *apiobjects.RootUser
	// 	if obj.Obj() != nil {
	// 		rootuser, ok = obj.Obj().(*apiobjects.RootUser)
	// 		if !ok {
	// 			return fmt.Errorf("error casting root user"), false
	// 		}
	// 	} else {
	// 		rootuser = &apiobjects.RootUser{}
	// 	}
	// 	rootwrap := apiobjects.SerWrapRootUser(rootuser)
	// 	rootwrap.UpdateLastTokenVersion()
	// 	tokenversion = rootwrap.GetLastGoodTokenVersion()
	// 	obj.Rewrap(rootwrap)
	// 	return nil, false
	// }, storeopts...)
	var userout *apiobjects.User

	err = apiobjects.CreateOrOverwriteUserByIdentity(userin.Identity, userin.AuthProvider, func(user *apiobjects.User, isnew bool) (err error, dodel bool) {
		// TODO: should we allow any user to be created, or only predefined users
		if isnew {
			user.GoodTokenVersion = 0
		} else {
			user.GoodTokenVersion++
		}
		user.UpdateLastTokenLookup()
		user.UpdateGoodTokenVersion()
		userout = user
		return
	})

	// make the session - its not committed
	sess := apiobjects.NewSessionForUser(userin)
	sess.AddToken(tokenid)

	// need to commit both token and session - and only commit them together

	// make a MutateObjects(obj...)

	if err != nil {
		log.Errorf("Root user token not updated. MutateObject failed: %v", err)
		err = fmt.Errorf("token not updated. MutateObject failed: %w", err)
		return
	} else {
		log.Debugf("Root user token incremented")
	}

	claims := authware.GenClaimsForUser(userout, userin.Identity, userout.GoodTokenVersion, f.tokenDuration, sess, userin.FromIp)

	tok := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)

	f.mu.RLock()
	usekey := f.latestCachedKey
	f.mu.RUnlock()
	if usekey == nil {
		log.Errorf("lastCachedKey is nil")
		return "", "", fmt.Errorf("lastCachedKey is nil")
	}
	token, err = tok.SignedString([]byte(usekey.Key))
	if err != nil {
		return "", "", err
	}

	return token, tokenid, nil
}

// ValidateToken validates and decrypts the token using one of the N keys.
func (f *JWTFactory) ValidateToken(tokenString string) (*authware.Claims, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	var claims authware.Claims
	token, err := jwt.ParseWithClaims(tokenString, &claims, func(token *jwt.Token) (interface{}, error) {
		return f.keys, nil
	})
	if err == nil && token.Valid {
		log.Infof("token signature validated: %v", claims)
		return &claims, nil
	}
	if err != nil {
		log.Debugf("error parsing token: %v", err)
	}
	return nil, fmt.Errorf("invalid token: %v", err)
}

func (f *JWTFactory) StoreUserToken(tk *apiobjects.StoredToken) (err error) {
	return fmt.Errorf("not implemented")
}

func (f *JWTFactory) LookupUserToken(tokenid string) (tk *apiobjects.StoredToken, err error) {
	return nil, fmt.Errorf("not implemented")
}

func (f *JWTFactory) DeleteUserToken(tokenid string) (err error) {
	return fmt.Errorf("not implemented")
}
