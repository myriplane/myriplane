// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package apireq

import (
	"strings"
	"testing"
	"time"

	"github.com/myriplane/pkg/store/etcd"
	"github.com/stretchr/testify/assert"
)

func TestNewApiRequest(t *testing.T) {
	resetForTest()
	store, err := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
		return
	}
	assert.NoError(t, err)
	assert.NotNil(t, store)
	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store)

	// Get the API queue
	queue := GetAPIQueue()

	// Define a RequestFunc that completes successfully
	requestFunc := func(uuid string) (dat string, err error) {
		// Simulate some work
		time.Sleep(100 * time.Millisecond)
		// Complete the request
		err = queue.CompleteApiRequest(uuid, SUCCESS, "", dat, nil)
		if err != nil {
			return
		}
		dat = "Hello3"
		return
	}

	// Create a new API request
	resp, err := queue.NewApiRequest(requestFunc, "testtoken")
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, uint32(PENDING), resp.Status.Status)

	// Wait for the request to complete with retries
	var response *ApiResponse
	for i := 0; i < 10; i++ {
		time.Sleep(100 * time.Millisecond)
		response, err = queue.GetResponse(resp.Status.Uuid)
		if err == nil && response != nil && response.Status.Status == SUCCESS {
			break
		}
	}

	assert.NoError(t, err)
	assert.NotNil(t, response)
	assert.Equal(t, "/testapireqqueue", queue.keypath)
	assert.Equal(t, uint32(SUCCESS), response.Status.Status)
	assert.Equal(t, "Hello3", response.Status.Data)
	assert.Equal(t, "testtoken", response.Status.Tokenid)
}

func TestCompleteApiRequest(t *testing.T) {
	resetForTest()
	store, err := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
		return
	}

	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store)

	queue := GetAPIQueue()

	// Create a new API request
	requestFunc := func(uuid string) (dat string, err error) {
		return
	}
	resp, err := queue.NewApiRequest(requestFunc, "testtoken")
	assert.NoError(t, err)

	err = queue.AddErrorsToRequest(resp.Status.Uuid, "something", "something else")
	assert.NoError(t, err)
	// Manually complete the request with FAILED status
	err = queue.CompleteApiRequest(resp.Status.Uuid, FAILED, "Simulated failure", "", nil)
	assert.NoError(t, err)

	// Retrieve the response
	response, err := queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	assert.NotNil(t, response)
	assert.Equal(t, uint32(FAILED), response.Status.Status)
	assert.True(t, strings.HasSuffix(response.Status.ErrorInfo[2], "Simulated failure"))
}

func TestCompleteApiRequestNoFunc(t *testing.T) {
	resetForTest()
	store, err := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
		return
	}

	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store)

	queue := GetAPIQueue()

	// Create a new API request
	// requestFunc := func(uuid string) (dat string, err error) {
	// 	return
	// }
	resp, err := queue.NewApiRequest(nil, "testtoken")
	assert.NoError(t, err)

	// Manually complete the request with FAILED status
	err = queue.CompleteApiRequest(resp.Status.Uuid, FAILED, "Simulated failure", "", nil)
	assert.NoError(t, err)

	// Retrieve the response
	response, err := queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	assert.NotNil(t, response)
	assert.Equal(t, uint32(FAILED), response.Status.Status)
	assert.True(t, strings.HasSuffix(response.Status.ErrorInfo[0], "Simulated failure"))
}

func TestCompleteApiRequestNoFuncData(t *testing.T) {
	resetForTest()
	store, err := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
		return
	}

	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store)

	queue := GetAPIQueue()

	// Create a new API request
	// requestFunc := func(uuid string) (dat string, err error) {
	// 	return
	// }
	resp, err := queue.NewApiRequest(nil, "testtoken")
	assert.NoError(t, err)

	testmsg := &TestMsg{
		Name:  "test",
		Value: "ok-a-success",
	}
	// Manually complete the request with FAILED status
	err = queue.CompleteApiRequest(resp.Status.Uuid, SUCCESS, "", "ok-a-success", testmsg)
	assert.NoError(t, err)

	// Retrieve the response
	response, err := queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	assert.NotNil(t, response)
	assert.Equal(t, uint32(SUCCESS), response.Status.Status)
	assert.Equal(t, "ok-a-success", response.Status.Data)
	assert.NotNil(t, response.Status.DataObj)
	var testmsg2 TestMsg
	err = response.Status.DataObj.UnmarshalTo(&testmsg2)
	assert.NoError(t, err)
	assert.Equal(t, "test", testmsg2.Name)
	assert.Equal(t, "ok-a-success", testmsg2.Value)
	assert.NotNil(t, response.DataObj)
	if response.DataObj == nil {
		t.Errorf("DataObj is nil")
		return
	}
	testmsg3, ok := response.DataObj.(*TestMsg)
	assert.True(t, ok)
	assert.Equal(t, "test", testmsg3.Name)
	assert.Equal(t, "ok-a-success", testmsg3.Value)
}

func TestCompleteApiRequestNoFuncDataClearCache(t *testing.T) {
	resetForTest()
	store, err := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
		return
	}

	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store)

	queue := GetAPIQueue()

	// Create a new API request
	// requestFunc := func(uuid string) (dat string, err error) {
	// 	return
	// }
	resp, err := queue.NewApiRequest(nil, "testtoken")
	assert.NoError(t, err)

	testmsg := &TestMsg{
		Name:  "test",
		Value: "ok-a-success",
	}
	// Manually complete the request with FAILED status
	err = queue.CompleteApiRequest(resp.Status.Uuid, SUCCESS, "", "ok-a-success", testmsg)
	assert.NoError(t, err)
	if err != nil {
		t.Errorf("Error completing request: %v", err)
		return
	}

	queue.ClearCache()

	// Retrieve the response
	response, err := queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	if err != nil {
		t.Errorf("Error getting response: %v", err)
		return
	}

	// Add debug print statements
	t.Logf("Response Status DataObj: %v", response.Status.DataObj)
	t.Logf("Response DataObj: %v", response.DataObj)

	assert.NotNil(t, response)
	assert.Equal(t, uint32(SUCCESS), response.Status.Status)
	assert.Equal(t, "ok-a-success", response.Status.Data)
	assert.NotNil(t, response.Status.DataObj)
	var testmsg2 TestMsg
	err = response.Status.DataObj.UnmarshalTo(&testmsg2)
	assert.NoError(t, err)
	assert.Equal(t, "test", testmsg2.Name)
	assert.Equal(t, "ok-a-success", testmsg2.Value)
	assert.NotNil(t, response.DataObj)
	if response.DataObj == nil {
		t.Errorf("DataObj is nil")
		return
	}
	testmsg3, ok := response.DataObj.(*TestMsg)
	assert.True(t, ok)
	assert.Equal(t, "test", testmsg3.Name)
	assert.Equal(t, "ok-a-success", testmsg3.Value)
}

func TestGetResponse(t *testing.T) {
	resetForTest()
	store, err := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
		return
	}

	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store)

	queue := GetAPIQueue()

	// Create a new API request
	requestFunc := func(uuid string) (dat string, err error) {
		// Simulate work and then complete the request
		time.Sleep(100 * time.Millisecond)
		err = queue.CompleteApiRequest(uuid, SUCCESS, "", "", nil)
		if err != nil {
			return
		}
		dat = "Hello2"
		return
	}
	resp, err := queue.NewApiRequest(requestFunc, "testtoken")
	assert.NoError(t, err)

	// Immediately get the response, should be PENDING
	response, err := queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	assert.NotNil(t, response)
	assert.Equal(t, uint32(PENDING), response.Status.Status)

	// Wait for the request to complete
	time.Sleep(200 * time.Millisecond)

	// Get the response again
	response, err = queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	assert.NotNil(t, response)
	assert.Equal(t, uint32(SUCCESS), response.Status.Status)
}

func TestCleanerFunction(t *testing.T) {
	resetForTest()
	store, _ := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))

	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store, WithCleanerInterval(1*time.Second), WithLifetimeApiReq(2*time.Second))

	queue := GetAPIQueue()

	// Create a new API request
	requestFunc := func(uuid string) (dat string, err error) {
		time.Sleep(100 * time.Millisecond)
		dat = "Hello"
		return
	}
	resp, err := queue.NewApiRequest(requestFunc, "testtoken")
	assert.NoError(t, err)

	// Ensure the request exists in storage
	key := store.Join(queue.keypath, resp.Status.Uuid)
	_, err = store.Get(key)
	assert.NoError(t, err)

	// Wait for the cleaner to potentially remove the request
	t.Logf("Sleeping for %v", 5*time.Second)
	time.Sleep(5 * time.Second)

	var ans []byte
	// Check if the request has been removed
	ans, err = store.Get(key)
	assert.NoError(t, err)
	assert.Zero(t, len(ans))

	resp, err = queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	// should be nil - since the request has been removed
	assert.Nil(t, resp)
	//	assert.Equal(t, uint32(PENDING), resp.Status.Status)
	// assert.Equal(t, "Hello", resp.Status.Data)

}

func TestCleanerFunctionNoFunc(t *testing.T) {
	resetForTest()
	store, _ := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))

	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store, WithCleanerInterval(1*time.Second), WithLifetimeApiReq(2*time.Second))

	queue := GetAPIQueue()

	// Create a new API request
	resp, err := queue.NewApiRequest(nil, "testtoken")
	assert.NoError(t, err)

	// Ensure the request exists in storage
	key := store.Join(queue.keypath, resp.Status.Uuid)
	_, err = store.Get(key)
	assert.NoError(t, err)

	// Wait for the cleaner to potentially remove the request
	t.Logf("Sleeping for %v", 5*time.Second)
	time.Sleep(5 * time.Second)

	var ans []byte
	// Check if the request has been removed
	ans, err = store.Get(key)
	assert.NoError(t, err)
	assert.Zero(t, len(ans))

	resp, err = queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	// should be nil - since the request has been removed
	assert.Nil(t, resp)
	//	assert.Equal(t, uint32(PENDING), resp.Status.Status)
	// assert.Equal(t, "Hello", resp.Status.Data)

}

func TestDataReturn(t *testing.T) {
	resetForTest()
	store, err := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))
	if err != nil {
		t.Fatalf("Failed to create test etcd store: %v", err)
	}

	// Initialize the API queue with mocks
	InitAPIQueue("/testapireqqueue", 10, store, WithCleanerInterval(1*time.Second), WithLifetimeApiReq(10*time.Second))

	queue := GetAPIQueue()

	// Create a new API request
	requestFunc := func(uuid string) (dat string, err error) {
		time.Sleep(100 * time.Millisecond)
		dat = "Hello"
		return
	}
	resp, err := queue.NewApiRequest(requestFunc, "testtoken")
	assert.NoError(t, err)

	// Ensure the request exists in storage
	key := store.Join(queue.keypath, resp.Status.Uuid)
	_, err = store.Get(key)
	assert.NoError(t, err)

	// Wait for the cleaner to potentially remove the request
	time.Sleep(3 * time.Second)

	// var ans []byte
	// Check if the request has been removed
	// ans, err = store.Get(key)
	// assert.NoError(t, err)
	// assert.Zero(t, len(ans))

	resp, err = queue.GetResponse(resp.Status.Uuid)
	assert.NoError(t, err)
	assert.Equal(t, uint32(SUCCESS), resp.Status.Status)
	assert.Equal(t, "Hello", resp.Status.Data)

}
