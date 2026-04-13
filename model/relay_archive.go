package model

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	cryptorand "crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/aliyun/aliyun-oss-go-sdk/oss"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type RelayArchiveRecord struct {
	RequestID          string            `json:"request_id"`
	UserID             int               `json:"user_id"`
	TokenID            int               `json:"token_id"`
	ChannelID          int               `json:"channel_id"`
	ChannelType        int               `json:"channel_type"`
	ChannelName        string            `json:"channel_name,omitempty"`
	ModelName          string            `json:"model_name,omitempty"`
	UpstreamModelName  string            `json:"upstream_model_name,omitempty"`
	RelayMode          int               `json:"relay_mode"`
	RelayFormat        string            `json:"relay_format,omitempty"`
	Method             string            `json:"method,omitempty"`
	RequestPath        string            `json:"request_path,omitempty"`
	UpstreamURL        string            `json:"upstream_url,omitempty"`
	RequestHeaders     map[string]string `json:"request_headers,omitempty"`
	RequestBody        string            `json:"request_body,omitempty"`
	ResponseStatusCode int               `json:"response_status_code"`
	ResponseHeaders    map[string]string `json:"response_headers,omitempty"`
	ResponseBody       string            `json:"response_body,omitempty"`
	IsStream           bool              `json:"is_stream"`
	RetryIndex         int               `json:"retry_index"`
	StartedAt          int64             `json:"started_at"`
	RecordedAt         int64             `json:"recorded_at"`
	RequestBodySize    int               `json:"request_body_size"`
	ResponseBodySize   int               `json:"response_body_size"`
}

var (
	relayArchiveQueue     = make([][]byte, 0, 256)
	relayArchiveQueueSize = 0
	relayArchiveQueueLock sync.Mutex
)

func AppendRelayArchive(record *RelayArchiveRecord) {
	if record == nil || !common.RelayArchiveEnabled {
		return
	}
	record.RecordedAt = time.Now().Unix()
	line, err := buildRelayArchiveLine(record)
	if err != nil {
		common.SysError("build relay archive line failed: " + err.Error())
		return
	}

	relayArchiveQueueLock.Lock()
	relayArchiveQueue = append(relayArchiveQueue, line)
	relayArchiveQueueSize += len(line)
	shouldFlush := relayArchiveQueueSize >= maxRelayArchiveMemorySize()
	relayArchiveQueueLock.Unlock()

	if shouldFlush {
		FlushRelayArchive()
	}
}

func StartRelayArchiveFlushTask() {
	for {
		time.Sleep(time.Duration(maxRelayArchiveFlushInterval()) * time.Second)
		FlushRelayArchive()
	}
}

func FlushRelayArchive() {
	if !common.RelayArchiveEnabled {
		return
	}

	relayArchiveQueueLock.Lock()
	if len(relayArchiveQueue) == 0 {
		relayArchiveQueueLock.Unlock()
		return
	}
	records := relayArchiveQueue
	recordsSize := relayArchiveQueueSize
	relayArchiveQueue = make([][]byte, 0, 256)
	relayArchiveQueueSize = 0
	relayArchiveQueueLock.Unlock()

	if err := flushRelayArchiveToFile(records); err != nil {
		common.SysError("flush relay archive failed: " + err.Error())
		relayArchiveQueueLock.Lock()
		relayArchiveQueue = append(records, relayArchiveQueue...)
		relayArchiveQueueSize += recordsSize
		relayArchiveQueueLock.Unlock()
	}
}

func flushRelayArchiveToFile(records [][]byte) error {
	if len(records) == 0 {
		return nil
	}
	payload, err := buildRelayArchivePayload(records)
	if err != nil {
		return err
	}
	target, err := writeRelayArchivePayload(payload)
	if err != nil {
		return err
	}
	common.SysLog("relay archive flushed: " + target + ", records=" + strconv.Itoa(len(records)))
	return nil
}

func buildRelayArchiveLine(record *RelayArchiveRecord) ([]byte, error) {
	line, err := common.Marshal(record)
	if err != nil {
		return nil, err
	}
	line = append(line, '\n')
	return line, nil
}

func getRelayArchiveFilePath(objectName string) (string, error) {
	baseDir := common.RelayArchiveDir
	if baseDir == "" {
		baseDir = "relay-archive"
	}
	if !filepath.IsAbs(baseDir) {
		if common.LogDir != nil && *common.LogDir != "" {
			baseDir = filepath.Join(*common.LogDir, baseDir)
		} else {
			baseDir = filepath.Clean(baseDir)
		}
	}
	fullPath := filepath.Join(baseDir, filepath.FromSlash(objectName))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
		return "", err
	}
	return fullPath, nil
}

const relayArchiveSuffixCharset = "abcdefghijklmnopqrstuvwxyz0123456789"

func randomRelayArchiveSuffix(n int) string {
	if n <= 0 {
		n = 6
	}
	b := make([]byte, n)
	randomBytes := make([]byte, n)
	if _, err := cryptorand.Read(randomBytes); err != nil {
		now := strconv.FormatInt(time.Now().UnixNano(), 36)
		if len(now) >= n {
			return now[len(now)-n:]
		}
		return now
	}
	for i := range b {
		b[i] = relayArchiveSuffixCharset[int(randomBytes[i])%len(relayArchiveSuffixCharset)]
	}
	return string(b)
}

func buildRelayArchiveObjectName() string {
	now := time.Now()
	objectName := now.Format("20060102") + "/" + now.Format("150405") + "-" + randomRelayArchiveSuffix(6) + ".jsonl.gz"
	prefix := strings.TrimSpace(common.RelayArchivePrefix)
	prefix = strings.ReplaceAll(prefix, "\\", "/")
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return objectName
	}
	return prefix + "/" + objectName
}

func buildRelayArchivePayload(records [][]byte) ([]byte, error) {
	var payload bytes.Buffer
	gzipWriter := gzip.NewWriter(&payload)
	writer := bufio.NewWriterSize(gzipWriter, 64*1024)

	for _, record := range records {
		if _, err := writer.Write(record); err != nil {
			_ = writer.Flush()
			_ = gzipWriter.Close()
			return nil, err
		}
	}
	if err := writer.Flush(); err != nil {
		_ = gzipWriter.Close()
		return nil, err
	}
	if err := gzipWriter.Close(); err != nil {
		return nil, err
	}
	return payload.Bytes(), nil
}

func writeRelayArchivePayload(payload []byte) (string, error) {
	objectName := buildRelayArchiveObjectName()
	switch strings.ToLower(strings.TrimSpace(common.RelayArchiveStorageType)) {
	case "", "local":
		return writeRelayArchiveToLocal(objectName, payload)
	case "aliyun_oss", "aliyun-oss", "oss":
		return writeRelayArchiveToOSS(objectName, payload)
	case "s3":
		return writeRelayArchiveToS3(objectName, payload)
	default:
		return "", fmt.Errorf("unsupported relay archive storage type: %s", common.RelayArchiveStorageType)
	}
}

func writeRelayArchiveToLocal(objectName string, payload []byte) (string, error) {
	filePath, err := getRelayArchiveFilePath(objectName)
	if err != nil {
		return "", err
	}
	fd, err := os.OpenFile(filePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return "", err
	}
	defer fd.Close()
	if _, err = fd.Write(payload); err != nil {
		return "", err
	}
	return filePath, nil
}

func writeRelayArchiveToOSS(objectName string, payload []byte) (string, error) {
	if common.RelayArchiveOSSEndpoint == "" || common.RelayArchiveOSSBucket == "" || common.RelayArchiveOSSAccessKeyID == "" || common.RelayArchiveOSSAccessKeySecret == "" {
		return "", fmt.Errorf("aliyun oss relay archive config is incomplete")
	}
	client, err := oss.New(common.RelayArchiveOSSEndpoint, common.RelayArchiveOSSAccessKeyID, common.RelayArchiveOSSAccessKeySecret)
	if err != nil {
		return "", err
	}
	bucket, err := client.Bucket(common.RelayArchiveOSSBucket)
	if err != nil {
		return "", err
	}
	err = bucket.PutObject(objectName, bytes.NewReader(payload), oss.ContentType("application/gzip"))
	if err != nil {
		return "", err
	}
	return "oss://" + common.RelayArchiveOSSBucket + "/" + objectName, nil
}

func writeRelayArchiveToS3(objectName string, payload []byte) (string, error) {
	if common.RelayArchiveS3Bucket == "" || common.RelayArchiveS3AccessKeyID == "" || common.RelayArchiveS3SecretAccessKey == "" {
		return "", fmt.Errorf("s3 relay archive config is incomplete")
	}
	region := strings.TrimSpace(common.RelayArchiveS3Region)
	if region == "" {
		region = "us-east-1"
	}

	options := make([]func(*awsconfig.LoadOptions) error, 0, 3)
	options = append(options,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			common.RelayArchiveS3AccessKeyID,
			common.RelayArchiveS3SecretAccessKey,
			"",
		)),
	)
	if common.RelayArchiveS3Endpoint != "" {
		options = append(options, awsconfig.WithBaseEndpoint(common.RelayArchiveS3Endpoint))
	}

	cfg, err := awsconfig.LoadDefaultConfig(context.Background(), options...)
	if err != nil {
		return "", err
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = common.RelayArchiveS3UsePathStyle
	})
	_, err = client.PutObject(context.Background(), &s3.PutObjectInput{
		Bucket:      aws.String(common.RelayArchiveS3Bucket),
		Key:         aws.String(objectName),
		Body:        bytes.NewReader(payload),
		ContentType: aws.String("application/gzip"),
	})
	if err != nil {
		return "", err
	}
	return "s3://" + common.RelayArchiveS3Bucket + "/" + objectName, nil
}

func RelayArchiveBody(body []byte) (string, int) {
	if len(body) == 0 {
		return "", 0
	}
	return string(body), len(body)
}

func CloneHeaderMap(header map[string][]string) map[string]string {
	if len(header) == 0 {
		return nil
	}
	result := make(map[string]string, len(header))
	for key, values := range header {
		if len(values) == 0 {
			continue
		}
		result[key] = values[0]
	}
	return result
}

type relayArchiveBody struct {
	body       io.ReadCloser
	buffer     []byte
	size       int
	finalize   func(body string, size int)
	finalized  bool
	finalizeMu sync.Mutex
}

func NewRelayArchiveBody(body io.ReadCloser, finalize func(body string, size int)) io.ReadCloser {
	return &relayArchiveBody{
		body:     body,
		buffer:   make([]byte, 0, 64*1024),
		finalize: finalize,
	}
}

func (r *relayArchiveBody) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	if n > 0 {
		r.size += n
		r.buffer = append(r.buffer, p[:n]...)
	}
	if err == io.EOF {
		r.runFinalize()
	}
	return n, err
}

func (r *relayArchiveBody) Close() error {
	err := r.body.Close()
	r.runFinalize()
	return err
}

func (r *relayArchiveBody) runFinalize() {
	r.finalizeMu.Lock()
	defer r.finalizeMu.Unlock()
	if r.finalized {
		return
	}
	r.finalized = true
	if r.finalize != nil {
		r.finalize(string(r.buffer), r.size)
	}
}

func maxRelayArchiveMemorySize() int {
	if common.RelayArchiveMemorySize <= 0 {
		return 64 * 1024 * 1024
	}
	return common.RelayArchiveMemorySize
}

func maxRelayArchiveFlushInterval() int {
	if common.RelayArchiveFlushInterval <= 0 {
		return 600
	}
	return common.RelayArchiveFlushInterval
}
