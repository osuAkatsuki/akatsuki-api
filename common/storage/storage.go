// Package storage keeps the images that players upload.
package storage

import (
	"bytes"
	"context"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

const timeout = 30 * time.Second

// Put saves a file, or replaces the one that was there.
func Put(key string, contentType string, content []byte) error {
	settings := common.GetSettings()
	client := s3.New(s3.Options{
		Region:       settings.AWS_REGION,
		BaseEndpoint: aws.String(settings.AWS_ENDPOINT_URL),
		Credentials: credentials.NewStaticCredentialsProvider(
			settings.AWS_ACCESS_KEY_ID, settings.AWS_SECRET_ACCESS_KEY, ""),
		// Not every provider knows the checksums that are sent otherwise.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	})
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(settings.AWS_BUCKET_NAME),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
		Body:        bytes.NewReader(content),
	})
	return err
}
