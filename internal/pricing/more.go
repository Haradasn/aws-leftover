package pricing

import "strings"

// Prices for the services added after the first release. Same caveats as the
// rest of this package: approximate us-east-1 list prices, not a bill.
const (
	S3StandardGBMonth      = 0.023
	ECRGBMonth             = 0.10
	DynamoDBGBMonth        = 0.25
	DynamoDBWCUHourly      = 0.00065
	DynamoDBRCUHourly      = 0.00013
	SecretMonthly          = 0.40
	KMSKeyMonthly          = 1.00
	SageMakerMLStorageGBMo = 0.14
	OpenSearchGP3GBMonth   = 0.122
	OpenSearchGP2GBMonth   = 0.135
)

// SageMaker ".large" hourly prices (notebook/Studio/hosting are close enough
// for ranking purposes).
var sageMakerLargeHourly = map[string]float64{
	"ml.t2": 0.0928, "ml.t3": 0.10, "ml.m5": 0.115, "ml.m6i": 0.115,
	"ml.c5": 0.102, "ml.c6i": 0.102, "ml.r5": 0.151,
}

var sageMakerExact = map[string]float64{
	"ml.g4dn.xlarge": 0.7364, "ml.g5.xlarge": 1.408, "ml.p3.2xlarge": 3.825,
}

// SageMakerHourly estimates the hourly price of a SageMaker ML instance type.
func SageMakerHourly(t string) (float64, bool) {
	if p, ok := sageMakerExact[t]; ok {
		return p, true
	}
	return familySize(t, sageMakerLargeHourly)
}

var openSearchLargeHourly = map[string]float64{
	"m5": 0.142, "m6g": 0.128, "m7g": 0.136, "c5": 0.125, "c6g": 0.113,
	"r5": 0.186, "r6g": 0.167, "r7g": 0.177,
}

var openSearchExact = map[string]float64{
	"t2.small": 0.036, "t2.medium": 0.073, "t3.small": 0.036, "t3.medium": 0.073,
}

// OpenSearchHourly estimates the hourly price of an OpenSearch Service data
// node type such as "t3.small.search".
func OpenSearchHourly(t string) (float64, bool) {
	t = strings.TrimSuffix(t, ".search")
	if p, ok := openSearchExact[t]; ok {
		return p, true
	}
	return familySize(t, openSearchLargeHourly)
}
