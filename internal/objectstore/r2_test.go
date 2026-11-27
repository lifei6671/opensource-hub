package objectstore

import (
	"context"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestR2PaginationAndListingError(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("prefix") != "isolated/events/" {
			t.Error("wrong prefix")
		}
		w.Header().Set("Content-Type", "application/xml")
		if r.URL.Query().Get("continuation-token") == "" {
			fmt.Fprint(w, `<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>page2</NextContinuationToken><Contents><Key>isolated/events/one.json</Key></Contents></ListBucketResult>`)
		} else {
			fmt.Fprint(w, `<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>isolated/events/two.json</Key></Contents></ListBucketResult>`)
		}
	}))
	defer server.Close()
	client := s3.New(s3.Options{Region: "auto", BaseEndpoint: aws.String(server.URL), Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""), UsePathStyle: true, HTTPClient: server.Client()})
	store := &R2{client: client, bucket: "test", prefix: "isolated/"}
	var keys []string
	if err := store.List(context.Background(), "events/", func(k string) error { keys = append(keys, k); return nil }); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || strings.Join(keys, ",") != "events/one.json,events/two.json" {
		t.Fatalf("pagination calls=%d keys=%v", calls, keys)
	}
}
