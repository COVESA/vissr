/**
* (C) 2023 Ford Motor Company
* (C) 2022 Geotab Inc
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"io"
	"bytes"
	"net/http"
	"net/url"
	"net"
	"os"
	"strconv"
	"strings"

	"fmt"
	"time"

	"github.com/akamensky/argparse"
	"github.com/covesa/vissr/utils"
	"github.com/gorilla/websocket"
	MQTT "github.com/eclipse/paho.mqtt.golang"
	pb "github.com/covesa/vissr/grpc_pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// the server components started as threads by vissv2server. If a component is commented out, it will not be started
var testedProtocols []string = []string{
	"http",
	"ws",
	"uds",
	"grpc",
	"mqtt",
}

var clientCert tls.Certificate
var caCertPool x509.CertPool

const (
	address = "0.0.0.0"
	name    = "VISSv2-gRPC-client"
)

var doneChannel []chan bool
var maxEvents int

var httpCommandList []string
var wsCommandList []string
var mqttCommandList []string
var grpcCommandList []string
var udsCommandList []string

const http_url = "http://0.0.0.0:8888"

func pathToUrl(path string) string {
	var url string = strings.Replace(path, ".", "/", -1)
	return "/" + url
}

func jsonToStructList(jsonList string) int {
	protocols := 0
	var reqList map[string]interface{}
	err := json.Unmarshal([]byte(jsonList), &reqList)
	if err != nil {
		fmt.Printf("jsonToStructList:error jsonList=%s", jsonList)
		return 0
	}
	if reqList["http"] != nil {
		httpCommandList = createList(reqList["http"])
		protocols++
	}
	if reqList["ws"] != nil {
		wsCommandList = createList(reqList["ws"])
		protocols++
	}
	if reqList["mqtt"] != nil {
		mqttCommandList = createList(reqList["mqtt"])
		protocols++
	}
	if reqList["grpc"] != nil {
		grpcCommandList = createList(reqList["grpc"])
		protocols++
	}
	if reqList["uds"] != nil {
		udsCommandList = createList(reqList["uds"])
		protocols++
	}
	return protocols
}

func createList(commandMap interface{}) []string {
	var commandList []string
	switch vv := commandMap.(type) {
	case []interface{}:
//		fmt.Println(vv, "is an array:, len=",len(vv))
		commandList = make([]string, len(vv))
		for i := 0; i < len(vv); i++ {
			commandList[i] = retrieveRequest(vv[i].(map[string]interface{}))
		}
	case map[string]interface{}:
//		fmt.Println(vv, "is a map:")
		commandList = make([]string, 1)
		commandList[0] = retrieveRequest(vv)
	default:
		fmt.Println(vv, "is of an unknown type")
	}
	return commandList
}

func retrieveRequest(jsonRequest map[string]interface{}) string {
	request, err := json.Marshal(jsonRequest)
	if err != nil {
		fmt.Print("retrieveRequest(): JSON array encode failed. ", err)
		return ""
	}
	return string(request)
}

// protocolIndex returns the index in doneChannel of the tester for a protocol, or -1 if it is unknown.
func protocolIndex(protocol string) int {
	switch protocol {
	case "http":
		return 0
	case "ws":
		return 1
	case "mqtt":
		return 2
	case "grpc":
		return 3
	case "uds":
		return 4
	}
	return -1
}

// startProtocolTester starts the tester for a protocol in a goroutine, which signals on the done
// channel of the protocol when it is finished. It returns false, and starts nothing, if the
// request file has no requests for the protocol.
func startProtocolTester(protocol string) bool {
	index := protocolIndex(protocol)
	if index < 0 {
		return false
	}
	switch protocol {
	case "http":
		if len(httpCommandList) > 0 {
			go httpTesterRun(httpCommandList, doneChannel[index])
			return true
		}
	case "ws":
		if len(wsCommandList) > 0 {
			go wsTesterRun(wsCommandList, doneChannel[index])
			return true
		}
	case "mqtt":
		if len(mqttCommandList) > 0 {
			go mqttTesterRun(mqttCommandList, doneChannel[index])
			return true
		}
	case "grpc":
		if len(grpcCommandList) > 0 {
			go grpcTesterRun(grpcCommandList, doneChannel[index])
			return true
		}
	case "uds":
		if len(udsCommandList) > 0 {
			go udsTesterRun(udsCommandList, doneChannel[index])
			return true
		}
	}
	return false
}

// testDataFileName returns the name of the file with the requests to issue for an information type,
// where vehicleData is the HIM VehicleData profile (VSS), and data the HIM Data profile.
func testDataFileName(infoType string) string {
	if infoType == "data" {
		return "testRequests-data.json"
	}
	return "testRequests-vehicleData.json"
}

func createListFromFile(fname string) int {
	data, err := os.ReadFile(fname)
	if err != nil {
		fmt.Printf("Error reading file=%s", fname)
		return 0
	}
	return jsonToStructList(string(data))
}

func initVissV2WebSocket() *websocket.Conn {
	scheme := "ws"
	portNum := "8080"
	if secConfig.TransportSec == "yes" {
		scheme = "wss"
		portNum = secConfig.WsSecPort
		websocket.DefaultDialer.TLSClientConfig = &tls.Config{
			Certificates: []tls.Certificate{clientCert},
			RootCAs:      &caCertPool,
		}
	}
	var addr = flag.String("addr", "localhost:"+portNum, "http service address")
	dataSessionUrl := url.URL{Scheme: scheme, Host: *addr, Path: ""}
	subProtocol := make([]string, 1)
	subProtocol[0] = "VISSv2"
	dialer := websocket.Dialer{
		HandshakeTimeout: time.Second,
		ReadBufferSize:   1024,
		WriteBufferSize:  1024,
		Subprotocols:     subProtocol,
	}
	conn, _, err := dialer.Dial(dataSessionUrl.String(), nil)
	if err != nil {
		fmt.Printf("Data session dial error:%s\n", err)
		os.Exit(1)
	}
	return conn
}

func getWsResponse(conn *websocket.Conn, request []byte) string {
	err := conn.WriteMessage(websocket.BinaryMessage, request)
	if err != nil {
		fmt.Printf("Request error:%s\n", err)
		return ""
	}
	_, msg, err := conn.ReadMessage()
	if err != nil {
		fmt.Printf("Response error: %s\n", err)
		return ""
	}
	return string(msg)
}

func performWsCommand(command string, conn *websocket.Conn) {
	fmt.Printf("Request: %s\n", command)
	jsonResponse := getWsResponse(conn, []byte(command))
	fmt.Printf("Response: %s\n", jsonResponse)
	if strings.Contains(command, `"subscribe"`) {
		events := 0
		for {
			_, event, err := conn.ReadMessage()
			if err != nil {
				fmt.Printf("Notification error: %s\n", err)
				return
			}
			fmt.Printf("Notification: %s\n", string(event))
			events++
			if events == maxEvents {
				subscriptionId := utils.ExtractSubscriptionId(jsonResponse)
				unsubReq := `{"action":"unsubscribe", "subscriptionId":"` + subscriptionId + `", "requestId":"123"}`
				fmt.Printf(strconv.Itoa(maxEvents)+" events received. Terminating subscription session\n")
				performWsCommand(unsubReq, conn)
				return
			}
		}
	}
}

func getUdsResponse(conn net.Conn, buf *[]byte, request []byte) string {
	_, err := conn.Write(request)
	if err != nil {
		fmt.Printf("Request error:%s\n", err)
		return ""
	}
	n, err := conn.Read(*buf)
	if err != nil {
		fmt.Printf("Response error: %s\n", err)
		return ""
	}
	resp := string(*buf)
	return resp[:n]
}

func performUdsCommand(command string, conn net.Conn, buf *[]byte) {
	fmt.Printf("Request: %s\n", command)
	jsonResponse := getUdsResponse(conn, buf, []byte(command))
	fmt.Printf("Response: %s\n", jsonResponse)
	if strings.Contains(command, `"subscribe"`) {
		events := 0
		for {
			n, err := conn.Read(*buf)
			if err != nil {
				fmt.Printf("Notification error: %s\n", err)
				return
			}
			resp := string(*buf)
			fmt.Printf("Notification: %s\n", resp[:n])
			events++
			if events == maxEvents {
				subscriptionId := utils.ExtractSubscriptionId(jsonResponse)
				unsubReq := `{"action":"unsubscribe", "subscriptionId":"` + subscriptionId + `", "requestId":"123"}`
				fmt.Printf(strconv.Itoa(maxEvents)+" events received. Terminating subscription session\n")
				performUdsCommand(unsubReq, conn, buf)
				return
			}
		}
	}
}

// buildHttpRequest returns the HTTP method, URL and body for a request in the VISS JSON format.
// A request with a "data" array (multiple tree addressability Read, or multiple data Update) is sent as
// a POST to the root path with the data array in the body, see the HTTPS section of the VISS TRANSPORT specification.
// A request with a "path" is sent as before, a GET with the optional filter as a query, or a POST with the value as body.
func buildHttpRequest(reqMap map[string]interface{}) (method string, url string, body string, err error) {
	if data, isMulti := reqMap["data"]; isMulti {
		dataBody, marshalErr := json.Marshal(map[string]interface{}{"data": data})
		if marshalErr != nil {
			return "", "", "", marshalErr
		}
		return "POST", http_url + "/", string(dataBody), nil
	}
	path, ok := reqMap["path"].(string)
	if !ok {
		return "", "", "", fmt.Errorf("the request has neither a path nor a data array")
	}
	url = http_url + "/" + path
	if reqMap["action"] == "set" {
		value, ok := reqMap["value"].(string)
		if !ok {
			return "", "", "", fmt.Errorf("the set request has no string value")
		}
		return "POST", url, `{"value":"` + value + `"}`, nil
	}
	if reqMap["filter"] != nil {
		filter, filterErr := json.Marshal(reqMap["filter"])
		if filterErr != nil {
			return "", "", "", fmt.Errorf("filter syntax error: %s", filterErr)
		}
		url += `?filter=` + string(filter)
	}
	return "GET", url, "", nil
}

func performHttpCommand(command string) {
	var err error
	var req *http.Request
	var reqMap map[string]interface{}
	utils.MapRequest(command, &reqMap)
	method, url, body, buildErr := buildHttpRequest(reqMap)
	if buildErr != nil {
		fmt.Printf("HTTP request error: %s\n", buildErr)
		return
	}
	if method == "POST" {
		fmt.Printf("Request: POST: %s %s\n", url, body)
		req, err = http.NewRequest("POST", url, bytes.NewBuffer([]byte(body)))
	} else {
		fmt.Printf("Request: GET: %s\n", url)
		req, err = http.NewRequest("GET", url, nil)
	}
	if err != nil {
		fmt.Printf("HTTP request init error: %s\n", err)
		return
	}

	req.Header.Add("Content-Type", "application/json")
	client := &http.Client{}
	var resp *http.Response
	resp, err = client.Do(req)
	if err != nil {
		fmt.Printf("HTTP request call error: %s\n", err)
		return
	}
	defer resp.Body.Close()

	var bdy []byte
	bdy, err = io.ReadAll(resp.Body)
	if err != nil {
		fmt.Printf("HTTP response decode error: %s\n", err)
		return
	}
	fmt.Printf("Response: %s, %s\n", resp.Status, string(bdy))
}

func httpTesterRun(httpCommandList []string, doneChannel chan bool) {
	ok := true
	fmt.Printf("\n********** HTTP testing **************\n")
	for i := 0; i < len(httpCommandList); i++ {
		performHttpCommand(httpCommandList[i])
		fmt.Printf("\n\n")
		time.Sleep(1 * time.Second)
	}
	doneChannel <- ok
}

func wsTesterRun(wsCommandList []string, doneChannel chan bool) {
	ok := true
	conn := initVissV2WebSocket()
	fmt.Printf("\n********** Websocket testing **************\n")
	for i := 0; i < len(wsCommandList); i++ {
		performWsCommand(wsCommandList[i], conn)
		fmt.Printf("\n\n")
		time.Sleep(1 * time.Second)
	}
	doneChannel <- ok
}

func udsTesterRun(udsCommandList []string, doneChannel chan bool) {
	ok := true
	conn := initUnixDomainSocket()
	buf := make([]byte, 8192)
	fmt.Printf("\n********** Unix domain socket testing **************\n")
	for i := 0; i < len(wsCommandList); i++ {
		performUdsCommand(udsCommandList[i], conn, &buf)
		fmt.Printf("\n\n")
		time.Sleep(1 * time.Second)
	}
	doneChannel <- ok
}

func initUnixDomainSocket() net.Conn {
	conn, err := net.Dial("unix", "/var/tmp/vissv2/udsMgr.sock")
	if err != nil {
		fmt.Printf("initUnixDomainSocket: UDS Dial failed, err = %s", err)
		return nil
	}
	return conn
}

// getBrokerSocket returns the MQTT broker URL. The broker address is read from
// the MQTT_BROKER_ADDR environment variable, defaulting to a local broker
// (127.0.0.1). This matches the behavior of the server's mqttMgr.
func getBrokerSocket(isSecure bool) string {
	FVTAddr := os.Getenv("MQTT_BROKER_ADDR")
	if FVTAddr == "" {
		FVTAddr = "127.0.0.1"
	}
	if isSecure == true {
		return "ssl://" + FVTAddr + ":8883"
	}
	return "tcp://" + FVTAddr + ":1883"
}

// newMqttClient creates the MQTT client. It is a variable so that tests can supply a client that does not
// need a broker.
var newMqttClient = MQTT.NewClient

// mqttSubscribe connects to the broker and subscribes to topic. It returns the connected client, which the
// caller disconnects when the test is done, or an error if the broker cannot be reached or the subscription
// fails (the client is then disconnected). The process is not ended: testClient runs the tests of all
// protocols in one process, and a broker that is down must only fail the MQTT test.
func mqttSubscribe(brokerSocket string, topic string) (MQTT.Client, error) {
	fmt.Printf("mqttSubscribe:Topic=%s\n", topic)
	opts := MQTT.NewClientOptions().AddBroker(brokerSocket)
	opts.SetDefaultPublishHandler(publishHandler)

	c := newMqttClient(opts)
	if token := c.Connect(); token.Wait() && token.Error() != nil {
		return nil, token.Error()
	}
	if token := c.Subscribe(topic, 0, nil); token.Wait() && token.Error() != nil {
		c.Disconnect(250)
		return nil, token.Error()
	}
	return c, nil
}

var events int = 0
var brokerSocket, clientTopic, serverTopic string
// messageKind tells what a message from the server is, from its action: "subscribe" (the response to a
// subscribe request), "subscription" (an event of a subscription), or "" (any other response). It looks at
// the action field and not at the text of the message: a response to a get that has the word "subscribe" in
// a value was counted as a subscribe response before, which put the count of events out.
func messageKind(payload []byte) string {
	var m map[string]interface{}
	if err := json.Unmarshal(payload, &m); err != nil {
		return ""
	}
	switch action, _ := m["action"].(string); action {
	case "subscribe", "subscription":
		return action
	}
	return ""
}

var publishHandler MQTT.MessageHandler = func(client MQTT.Client, msg MQTT.Message) {
//	fmt.Printf("Topic=%s\n", msg.Topic())
	kind := messageKind(msg.Payload())
	if kind == "subscribe" {
		fmt.Printf("Response=%s\n", string(msg.Payload()))
		events++
	} else 
	if kind == "subscription" {
		if events == 1 {
			fmt.Printf("\n")
		}
		fmt.Printf("Event=%s\n", string(msg.Payload()))
		events++
		if events == maxEvents+1 {
				subscriptionId := utils.ExtractSubscriptionId(string(msg.Payload()))
				unsubReq := `{"action":"unsubscribe", "subscriptionId":"` + subscriptionId + `", "requestId":"123"}`
				fmt.Printf(strconv.Itoa(maxEvents)+" events received. Unsubscribing to subscription session\n")
				if err := publishVissV2Request(brokerSocket, unsubReq, clientTopic, serverTopic); err != nil {
					fmt.Printf("Unsubscribe request not sent: %v\n", err)
				}
				events = 0
		}
	} else {
		fmt.Printf("Response=%s\n\n", string(msg.Payload()))
	}
}

func publishVissV2Request(brokerSocket string, request string, clientTopic string, serverTopic string) error {
	payload := `{"topic":"` + clientTopic + `", "request":` + request + `}`
	return publishMessage(brokerSocket, serverTopic, payload) // serverTopic already has the form /<VIN>/Vehicle
}

// publishMessage connects to the broker, publishes the payload on topic and disconnects. It returns an error
// if the broker cannot be reached or the publish fails.
func publishMessage(brokerSocket string, topic string, payload string) error {
	fmt.Printf("publishMessage:Topic=%s, Request=%s\n", topic, payload)
	opts := MQTT.NewClientOptions().AddBroker(brokerSocket)

	c := newMqttClient(opts)
	if token := c.Connect(); token.Wait() && token.Error() != nil {
		return token.Error()
	}
	defer c.Disconnect(250)
	token := c.Publish(topic, 0, false, payload)
	token.Wait()
	return token.Error()
}

// mqttTesterRun runs the MQTT requests and then signals doneChannel. If the broker cannot be reached the
// MQTT test fails with a message and still signals, so that the tests of the other protocols are not held up
// or ended.
func mqttTesterRun(mqttCommandList []string, doneChannel chan bool) {
	ok := true
	fmt.Printf("\n********** MQTT testing **************\n")
	brokerSocket = getBrokerSocket(false)
	clientTopic = "VISS/testClient"
	subscriber, err := mqttSubscribe(brokerSocket, clientTopic)
	if err != nil {
		fmt.Printf("MQTT testing skipped: cannot subscribe to %s on %s: %v\n", clientTopic, brokerSocket, err)
		doneChannel <- false
		return
	}
	defer subscriber.Disconnect(250)
	serverTopic = getVissV2Topic()
	for i := 0; i < len(mqttCommandList); i++ {
		if err := publishVissV2Request(brokerSocket, mqttCommandList[i], clientTopic, serverTopic); err != nil {
			fmt.Printf("Request not sent: %v\n", err)
			ok = false
		}
		time.Sleep(2 * time.Second)
	}
	doneChannel <- ok
}

func getVissV2Topic() string {
	vin := os.Getenv("MQTT_VIN")
	if vin == "" {
		return "/VIN123/Vehicle"
	}
	fmt.Printf("getVissV2Topic: using MQTT_VIN env var, topic=/%s/Vehicle\n", vin)
	return "/" + vin + "/Vehicle"
}

func initGrpcSession() *grpc.ClientConn {
	var conn *grpc.ClientConn
	var err error
	if secConfig.TransportSec == "yes" {
		config := &tls.Config{
			Certificates: []tls.Certificate{clientCert},
			RootCAs:      &caCertPool,
		}
		tlsCredentials := credentials.NewTLS(config)
		portNo := secConfig.GrpcSecPort
		conn, err = grpc.Dial(address+portNo, grpc.WithTransportCredentials(tlsCredentials), grpc.WithBlock())
	} else {
		// grpc.Dial

//		fmt.Printf("connecting to port = 8887")
		conn, err = grpc.Dial(address+":8887", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithBlock())
	}
	if err != nil {
		fmt.Printf("did not connect: %v", err)
		return nil
	}
	return conn
}

func performGrpcCommand(vssRequest string, client pb.VISSClient) {
	var reqMap map[string]interface{}
	utils.MapRequest(vssRequest, &reqMap)
	fmt.Printf("Request=:%s\n", vssRequest)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	switch reqMap["action"].(string) {
	case "get":
		if _, isMultiGet := reqMap["data"]; isMultiGet {
			// VISSv3.2 Multiple Tree Addressability Read (CORE section
			// 5.1.1.2): a top-level "data" array of paths, dispatched to
			// the additive MultiGetRequest RPC instead of GetRequest.
			pbRequest := utils.MultiGetRequestJsonToPb(vssRequest)
			pbResponse, err := client.MultiGetRequest(ctx, pbRequest)
			if err == nil {
				vssResponse := utils.MultiGetResponsePbToJson(pbResponse)
				fmt.Printf("Response:%s\n\n", vssResponse)
			} else {
				fmt.Printf("Response error:%s\n", err)
			}
			break
		}
		pbRequest := utils.GetRequestJsonToPb(vssRequest)
		pbResponse, err := client.GetRequest(ctx, pbRequest)
		if err == nil {
			vssResponse := utils.GetResponsePbToJson(pbResponse)
			fmt.Printf("Response:%s\n\n", vssResponse)
		} else {
			fmt.Printf("Response error:%s\n", err)
		}
	case "set":
		if _, isMultiSet := reqMap["data"]; isMultiSet {
			// VISSv3.2 Multiple Data Update (CORE section 5.2.2): a
			// top-level "data" array of {path,value} objects, dispatched
			// to the additive MultiSetRequest RPC instead of SetRequest.
			pbRequest := utils.MultiSetRequestJsonToPb(vssRequest)
			pbResponse, err := client.MultiSetRequest(ctx, pbRequest)
			if err == nil {
				vssResponse := utils.SetResponsePbToJson(pbResponse)
				fmt.Printf("Response:%s\n\n", vssResponse)
			} else {
				fmt.Printf("Response error:%s\n", err)
			}
			break
		}
		pbRequest := utils.SetRequestJsonToPb(vssRequest)
		pbResponse, err := client.SetRequest(ctx, pbRequest)
		if err == nil {
			vssResponse := utils.SetResponsePbToJson(pbResponse)
			fmt.Printf("Response:%s\n\n", vssResponse)
		} else {
			fmt.Printf("Response error:%s\n", err)
		}
	case "discover":
		pbRequest := utils.DiscoverRequestJsonToPb(vssRequest)
		pbResponse, err := client.DiscoverRequest(ctx, pbRequest)
		if err == nil {
			vssResponse := utils.DiscoverResponsePbToJson(pbResponse)
			fmt.Printf("Response:%s\n\n", vssResponse)
		} else {
			fmt.Printf("Response error:%s\n", err)
		}
	case "subscribe":
		pbRequest := utils.SubscribeRequestJsonToPb(vssRequest)
		stream, err := client.SubscribeRequest(ctx, pbRequest)
		if err == nil {
			events := 0
			for {
				pbResponse, err := stream.Recv()
				if err != nil {
					fmt.Printf("Error=%v when issuing request=:%s", err, vssRequest)
					break
				}
				events++
				vssResponse := utils.SubscribeStreamPbToJson(pbResponse)
				fmt.Printf("Received response:%s\n", vssResponse)
				if events == maxEvents+1 {
					subscriptionId := utils.ExtractSubscriptionId(vssResponse)
					unsubReq := `{"action":"unsubscribe", "subscriptionId":"` + subscriptionId + `", "requestId":"123"}`
					fmt.Printf(strconv.Itoa(maxEvents)+" events received. Terminating subscription session\n")
					performGrpcCommand(unsubReq, client)
					break
				}
			}
//			fmt.Printf("Response:%s\n\n", vssResponse)
		} else {
			fmt.Printf("Response error:%s\n", err)
		}
	case "unsubscribe":
		pbRequest := utils.UnsubscribeRequestJsonToPb(vssRequest)
		pbResponse, err := client.UnsubscribeRequest(ctx, pbRequest)
		if err == nil {
			vssResponse := utils.UnsubscribeResponsePbToJson(pbResponse)
			fmt.Printf("Response:%s\n\n", vssResponse)
		} else {
			fmt.Printf("Response error:%s\n", err)
		}
	}
}

func grpcTesterRun(grpcCommandList []string, doneChannel chan bool) {
	ok := true
	fmt.Printf("\n********** gRPC testing **************\n")
	conn := initGrpcSession()
	if conn == nil {
		fmt.Printf("Failed to connect to server. Exiting gRPC tests.\n")
		doneChannel <- ok
		return
	}
	defer conn.Close()
	client := pb.NewVISSClient(conn)
	for i := 0; i < len(grpcCommandList); i++ {
		performGrpcCommand(grpcCommandList[i], client)
		time.Sleep(1 * time.Second)
	}
	doneChannel <- ok
}

func waitForKey(message string) {
	var anyKey string
	fmt.Printf(message)
	fmt.Scanf("%s", &anyKey)
}

func main() {
	// Create new parser object
	parser := argparse.NewParser("print", "Test client")

	// Create flags
//	prot := parser.Selector("p", "protocol", []string{"http", "ws"}, &argparse.Options{Required: false,
//		Help: "Protocol must be either http or websocket", Default: "ws"})
	infoType := parser.Selector("i", "infoType", []string{"vehicleData", "data"}, &argparse.Options{Required: false,
		Help: "Information type must be either vehicleData or data", Default: "vehicleData"})
	maxEvnts := parser.Int("m", "maxEvents", &argparse.Options{Required: false, Help: "Max subscription events before unsubscribe", Default: 2})
	logFile := parser.Flag("", "logfile", &argparse.Options{Required: false, Help: "outputs to logfile in ./logs folder"})
	logLevel := parser.Selector("", "loglevel", []string{"trace", "debug", "info", "warn", "error", "fatal", "panic"}, &argparse.Options{
		Required: false,
		Help:     "changes log output level",
		Default:  "info"})

	// Parse input
	err := parser.Parse(os.Args)
	if err != nil {
		fmt.Print(parser.Usage(err))
		//exits due to required info not provided by user
		os.Exit(1)
	}
	maxEvents = *maxEvnts

	utils.InitLog("testClient-log.txt", "./logs", *logFile, *logLevel)  //used in utils functions...

	readTransportSecConfig()
	fmt.Printf("secConfig.TransportSec=%s", secConfig.TransportSec)
	if secConfig.TransportSec == "yes" {
		caCertPool = *prepareTransportSecConfig()
	}

	doneChannel = make([]chan bool, len(testedProtocols))
	for i := 0; i < len(testedProtocols); i++ {
		doneChannel[i] = make(chan bool)
	}

	testDataFile := testDataFileName(*infoType)
	if createListFromFile(testDataFile) == 0 {
		fmt.Printf("Failed in creating list from %s", testDataFile)
		os.Exit(1)
	}

	time.Sleep(2 * time.Second)  //give the server a few secs to startup...

	for _, testedProtocol := range testedProtocols {
		// A protocol that has no requests in the request file is skipped. Only a started tester
		// sends on its done channel, so waiting for one that was not started would block forever.
		if !startProtocolTester(testedProtocol) {
			continue
		}
		ok := <- doneChannel[protocolIndex(testedProtocol)] // wait until each protocol tester is done
		waitForKey("Hit return key to continue:") // provide time to look at results before continue
		if !ok {
			break
		}
	}

//	waitForKey("Hit return key to terminate:")
}
