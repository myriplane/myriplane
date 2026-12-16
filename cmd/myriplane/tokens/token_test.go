// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tokens

// package tokens

// import (
// 	"fmt"
// 	"strings"
// 	"sync"
// 	"sync/atomic"
// 	"testing"
// 	"time"

// 	"github.com/myriplane/cmd/myriplane/app"
// 	etcd "github.com/myriplane/pkg/store/etcd"
// 	"golang.org/x/exp/rand"
// )

// const (
// 	test_namespace = "test-token-factory"
// )

// func TestCreateRootTokenAndVerify(t *testing.T) {
// 	t.Log("TestCreateRootTokenAndVerify")

// 	dur, err := time.ParseDuration("30s")
// 	if err != nil {
// 		t.Errorf("error parsing time %v", err)
// 		return
// 	}

// 	fmt.Println("TestSessionCreateAndDelete")

// 	store, err := etcd.MakeTestEtcdSessionStore(
// 		etcd.OptionTestEtcdConfigFolder("../../../"+etcd.ETCD_DEV_ETC_TEST),
// 		etcd.OptionTestUseNamespace(test_namespace))
// 	if err != nil {
// 		t.Errorf("Error creating etcd store: %v", err)
// 	}

// 	// root user must exist the database
// 	err = app.InitCoreObjects(store)
// 	if err != nil {
// 		t.Errorf("Error initializing objects: %v", err)
// 	}

// 	factory := NewJWTFactory(5, dur, "test-key-factory", store)

// 	stop := &atomic.Bool{}
// 	wgfactory := &sync.WaitGroup{}
// 	wg := &sync.WaitGroup{}

// 	// create a new root user

// 	wgfactory.Add(1)

// 	go func() {
// 		factory.RotateKeys()
// 		for stop.Load() == false {
// 			time.Sleep(10 * time.Second)
// 			t.Logf("--rotate keys called--")
// 			factory.RotateKeys()
// 		}
// 		wgfactory.Done()
// 	}()

// 	checktoken := func(tok string) {
// 		defer wg.Done()
// 		randomDuration := time.Duration(rand.Intn(5)+1) * time.Second
// 		time.Sleep(randomDuration)
// 		t.Logf("validating token after %v second", randomDuration)
// 		claims, err := factory.ValidateToken(tok)
// 		if err != nil {
// 			t.Errorf("Error validating token: %v", err)
// 			return
// 		}
// 		if claims == nil {
// 			t.Errorf("Error validating token: claims is nil")
// 			return
// 		}
// 		if claims.Subject != "root" {
// 			t.Errorf("Error validating token: issuer is not root")
// 			return
// 		}
// 		t.Logf("gettoken Done(): token: %s, tokid: %s", tok, claims.ID)
// 	}

// 	gettoken := func() {
// 		defer wg.Done()
// 		randomDuration := time.Duration(rand.Intn(5)+1) * time.Second
// 		time.Sleep(randomDuration)
// 		t.Logf("generating token after %v second", randomDuration)
// 		tok, tokid, err := factory.GenerateNewTokenForRoot("1.1.1.1")
// 		if err != nil {
// 			t.Errorf("Error generating token: %v", err)
// 			return
// 		}
// 		t.Logf("gettoken Done(): token: %s, tokid: %s", tok, tokid)
// 		wg.Add(1)
// 		go checktoken(tok)
// 	}

// 	t.Logf("Wait for 1 second before starting the factory")
// 	time.Sleep(1 * time.Second)

// 	for i := 0; i < 5; i++ {
// 		wg.Add(1)
// 		go gettoken()
// 	}

// 	wg.Wait()
// 	t.Logf("********************* Done. Stop the factory *****************")
// 	stop.Store(true)
// 	wgfactory.Wait()
// }

// func TestCreateRootTokenAndVerify2(t *testing.T) {
// 	t.Log("TestCreateRootTokenAndVerify")

// 	dur, err := time.ParseDuration("10s")
// 	if err != nil {
// 		t.Errorf("error parsing time %v", err)
// 		return
// 	}

// 	fmt.Println("TestSessionCreateAndDelete")

// 	store, err := etcd.MakeTestEtcdSessionStore(
// 		etcd.OptionTestEtcdConfigFolder("../../../"+etcd.ETCD_DEV_ETC_TEST),
// 		etcd.OptionTestUseNamespace(test_namespace))
// 	if err != nil {
// 		t.Errorf("Error creating etcd store: %v", err)
// 	}

// 	err = store.DeleteAll("test-key-factory")
// 	if err != nil {
// 		t.Errorf("Error deleting all factory keys: %v", err)
// 	}

// 	// root user must exist the database
// 	err = app.InitObjects(store)
// 	if err != nil {
// 		t.Errorf("Error initializing objects: %v", err)
// 	}

// 	factory := NewJWTFactory(5, dur, "test-key-factory", store)

// 	stop := &atomic.Bool{}
// 	wgfactory := &sync.WaitGroup{}
// 	wg := &sync.WaitGroup{}

// 	// create a new root user

// 	wgfactory.Add(1)

// 	go func() {
// 		factory.RotateKeys()
// 		// do it a few times - to check that
// 		factory.RotateKeys()
// 		factory.RotateKeys()
// 		factory.RotateKeys()
// 		for stop.Load() == false {
// 			time.Sleep(10 * time.Second)
// 			t.Logf("--rotate keys called--")
// 			factory.RotateKeys()
// 		}
// 		wgfactory.Done()
// 	}()

// 	checktoken := func(tok string) {
// 		defer wg.Done()
// 		randomDuration := time.Duration(rand.Intn(5)+1) * time.Second
// 		time.Sleep(randomDuration)
// 		t.Logf("validating token after %v second", randomDuration)
// 		claims, err := factory.ValidateToken(tok)
// 		if err != nil {
// 			t.Errorf("Error validating token: %v", err)
// 			return
// 		}
// 		if claims == nil {
// 			t.Errorf("Error validating token: claims is nil")
// 			return
// 		}
// 		if claims.Subject != "root" {
// 			t.Errorf("Error validating token: issuer is not root")
// 			return
// 		}
// 		t.Logf("gettoken Done(): token: %s, tokid: %s", tok, claims.ID)
// 	}

// 	gettoken := func() {
// 		defer wg.Done()
// 		randomDuration := time.Duration(rand.Intn(5)+1) * time.Second
// 		time.Sleep(randomDuration)
// 		t.Logf("generating token after %v second", randomDuration)
// 		tok, tokid, err := factory.GenerateNewTokenForRoot("1.1.1.1")
// 		if err != nil {
// 			t.Errorf("Error generating token: %v", err)
// 			return
// 		}
// 		t.Logf("gettoken Done(): token: %s, tokid: %s", tok, tokid)
// 		wg.Add(1)
// 		go checktoken(tok)
// 	}

// 	t.Logf("Wait for 1 second before starting the factory")
// 	time.Sleep(1 * time.Second)

// 	for i := 0; i < 5; i++ {
// 		wg.Add(1)
// 		go gettoken()
// 	}

// 	wg.Wait()
// 	t.Logf("********************* Done. Stop the factory *****************")
// 	stop.Store(true)
// 	wgfactory.Wait()
// }

// func TestOldKeys(t *testing.T) {
// 	t.Log("TestCreateRootTokenAndVerify")

// 	// keys will expire in 10s
// 	dur, err := time.ParseDuration("10s")
// 	if err != nil {
// 		t.Errorf("error parsing time %v", err)
// 		return
// 	}

// 	fmt.Println("TestSessionCreateAndDelete")

// 	store, err := etcd.MakeTestEtcdSessionStore(
// 		etcd.OptionTestEtcdConfigFolder("../../../"+etcd.ETCD_DEV_ETC_TEST),
// 		etcd.OptionTestUseNamespace(test_namespace))
// 	if err != nil {
// 		t.Errorf("Error creating etcd store: %v", err)
// 	}

// 	err = store.DeleteAll("test-key-factory")
// 	if err != nil {
// 		t.Errorf("Error deleting all factory keys: %v", err)
// 	}

// 	// root user must exist the database
// 	err = app.InitObjects(store)
// 	if err != nil {
// 		t.Errorf("Error initializing objects: %v", err)
// 	}
// 	// tokens expire in 1 secod
// 	dur2, err := time.ParseDuration("1s")
// 	if err != nil {
// 		t.Errorf("error parsing time %v", err)
// 		return
// 	}
// 	factory := NewJWTFactory(5, dur, "test-key-factory", store, OptionFactoryTokenDuration(dur2))

// 	factory.RotateKeys()
// 	//	time.Sleep(10 * time.Second)

// 	checktoken := func(tok string) {
// 		randomDuration := time.Duration(rand.Intn(5)+6) * time.Second
// 		time.Sleep(randomDuration)
// 		t.Logf("validating token after %v second", randomDuration)
// 		claims, err := factory.ValidateToken(tok)
// 		if err == nil {
// 			t.Errorf("Showed ok - but we know token is invalid: %v", err)
// 			return
// 		} else {
// 			if !strings.Contains(err.Error(), "token is expired") {
// 				t.Errorf("Error should show 'token is expired': %v", err.Error())
// 				return
// 			}
// 		}
// 		if claims != nil {
// 			t.Errorf("claims should nil")
// 			return
// 		}
// 	}

// 	gettoken := func() {
// 		t.Logf("generating token...")
// 		tok, tokid, err := factory.GenerateNewTokenForRoot("1.1.1.1")
// 		if err != nil {
// 			t.Errorf("Error generating token: %v", err)
// 			return
// 		}
// 		t.Logf("gettoken Done(): token: %s, tokid: %s", tok, tokid)
// 		checktoken(tok)
// 	}

// 	gettoken()

// 	t.Logf("********************* Done. Stop the factory *****************")
// }
