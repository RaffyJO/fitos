// SPDX-License-Identifier: AGPL-3.0-or-later

package garmin

// Wire types for the documented responses.
//
// Field names and JSON tags are exactly those in the official specification
// (docs/garmin-integration.md §4). Only the Go representation is lenient: see
// scalars.go for why every scalar uses Number, Text or Timestamp instead of a
// primitive.

// SummarizedActivity is one item of
// GET /activitylist-service/activities/search/activities.
type SummarizedActivity struct {
	ActivityID      int64     `json:"activityId"`
	ActivityName    Text      `json:"activityName"`
	StartTimeLocal  Timestamp `json:"startTimeLocal"`
	StartTimeGMT    Timestamp `json:"startTimeGMT"`
	BeginTimestamp  Number    `json:"beginTimestamp"`
	Distance        Number    `json:"distance"`
	Duration        Number    `json:"duration"`
	ElapsedDuration Number    `json:"elapsedDuration"`
	MovingDuration  Number    `json:"movingDuration"`
	ElevationGain   Number    `json:"elevationGain"`
	ElevationLoss   Number    `json:"elevationLoss"`
	Calories        Number    `json:"calories"`
	AverageHR       Number    `json:"averageHR"`
	MaxHR           Number    `json:"maxHR"`
	Steps           Number    `json:"steps"`
	AvgPower        Number    `json:"avgPower"`
	MaxPower        Number    `json:"maxPower"`
	NormPower       Number    `json:"normPower"`
	AerobicTE       Number    `json:"aerobicTrainingEffect"`
	AnaerobicTE     Number    `json:"anaerobicTrainingEffect"`
	TSS             Number    `json:"trainingStressScore"`
	VO2Max          Number    `json:"vO2MaxValue"`

	ActivityType struct {
		TypeKey Text `json:"typeKey"`
	} `json:"activityType"`
	EventType struct {
		TypeKey Text `json:"typeKey"`
	} `json:"eventType"`
}

// ActivityDetail is the documented subset of ActivitySummaryDTO.
type ActivityDetail struct {
	ActivityID   int64 `json:"activityId"`
	ActivityName Text  `json:"activityName"`
	LocationName Text  `json:"locationName"`

	ActivityTypeDTO struct {
		TypeKey Text `json:"typeKey"`
	} `json:"activityTypeDTO"`
	EventTypeDTO struct {
		TypeKey Text `json:"typeKey"`
	} `json:"eventTypeDTO"`
	MetadataDTO struct {
		Manufacturer Text   `json:"manufacturer"`
		LapCount     Number `json:"lapCount"`
	} `json:"metadataDTO"`
	SplitSummaries []struct {
		StartTimeGMT    Timestamp `json:"startTimeGMT"`
		Distance        Number    `json:"distance"`
		Duration        Number    `json:"duration"`
		AverageHR       Number    `json:"averageHR"`
		MaxHR           Number    `json:"maxHR"`
		AveragePower    Number    `json:"averagePower"`
		NormalizedPower Number    `json:"normalizedPower"`
	} `json:"splitSummaries"`
}

// DailySummary is the documented subset of UserDailySummaryDto.
type DailySummary struct {
	CalendarDate Text   `json:"calendarDate"`
	TotalSteps   Number `json:"totalSteps"`
	StepGoal     Number `json:"dailyStepGoal"`
	DistanceM    Number `json:"totalDistanceMeters"`

	TotalCalories  Number `json:"totalKilocalories"`
	ActiveCalories Number `json:"activeKilocalories"`
	BMRCalories    Number `json:"bmrKilocalories"`

	RestingHR Number `json:"restingHeartRate"`
	MinHR     Number `json:"minHeartRate"`
	MaxHR     Number `json:"maxHeartRate"`

	AvgStress       Number `json:"averageStressLevel"`
	MaxStress       Number `json:"maxStressLevel"`
	StressQualifier Text   `json:"stressQualifier"`

	BodyBatteryCharged Number `json:"bodyBatteryChargedValue"`
	BodyBatteryDrained Number `json:"bodyBatteryDrainedValue"`
	BodyBatteryHighest Number `json:"bodyBatteryHighestValue"`
	BodyBatteryLowest  Number `json:"bodyBatteryLowestValue"`
	BodyBatteryAtWake  Number `json:"bodyBatteryAtWakeTime"`

	AverageSpo2 Number `json:"averageSpo2"`
	LowestSpo2  Number `json:"lowestSpo2"`
	Respiration Number `json:"avgWakingRespirationValue"`

	ModerateIntensity Number `json:"moderateIntensityMinutes"`
	VigorousIntensity Number `json:"vigorousIntensityMinutes"`
	FloorsAscended    Number `json:"floorsAscended"`
	HydrationML       Number `json:"hydrationValueInML"`
}

// SleepDay is one DailySleepDTO.
type SleepDay struct {
	CalendarDate      Text      `json:"calendarDate"`
	SleepTimeSeconds  Number    `json:"sleepTimeSeconds"`
	NapTimeSeconds    Number    `json:"napTimeSeconds"`
	SleepStartGMT     Timestamp `json:"sleepStartTimestampGMT"`
	SleepEndGMT       Timestamp `json:"sleepEndTimestampGMT"`
	DeepSleepSeconds  Number    `json:"deepSleepSeconds"`
	LightSleepSeconds Number    `json:"lightSleepSeconds"`
	RemSleepSeconds   Number    `json:"remSleepSeconds"`
	AwakeSleepSeconds Number    `json:"awakeSleepSeconds"`
	AwakeCount        Number    `json:"awakeCount"`
	AvgHeartRate      Number    `json:"avgHeartRate"`
	AvgSpo2           Number    `json:"averageSpO2Value"`
	LowestSpo2        Number    `json:"lowestSpO2Value"`
	AvgRespiration    Number    `json:"averageRespirationValue"`
	AvgSleepStress    Number    `json:"avgSleepStress"`
}

// HRVDay is one HrvSummaryDTO.
type HRVDay struct {
	CalendarDate   Text   `json:"calendarDate"`
	WeeklyAvg      Number `json:"weeklyAvg"`
	LastNightAvg   Number `json:"lastNightAvg"`
	LastNight5Min  Number `json:"lastNight5MinHigh"`
	Status         Text   `json:"status"`
	FeedbackPhrase Text   `json:"feedbackPhrase"`
	Baseline       struct {
		LowUpper      Number `json:"lowUpper"`
		BalancedLow   Number `json:"balancedLow"`
		BalancedUpper Number `json:"balancedUpper"`
	} `json:"baseline"`
}

// HRVResponse is HrvDailySummaryDTO.
type HRVResponse struct {
	Summaries []HRVDay `json:"hrvSummaries"`
}

// WeightResponse is the documented subset of WeightRangeDTO.
type WeightResponse struct {
	DailyWeightSummaries []struct {
		SummaryDate Text   `json:"summaryDate"`
		MinWeight   Number `json:"minWeight"`
		MaxWeight   Number `json:"maxWeight"`
		AllMetrics  []struct {
			Weight       Number `json:"weight"`
			WeightG      Number `json:"weightInGrams"`
			CalendarDate Text   `json:"calendarDate"`
		} `json:"allWeightMetrics"`
	} `json:"dailyWeightSummaries"`
}

// tokenResponse is only used for the defensive JSON-envelope branch; the real
// token response is a bare JWT (token.go).
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	AccessToken2 string `json:"accessToken"`
	ExpiresIn    Number `json:"expires_in"`
	ExpiresIn2   Number `json:"expiresIn"`
}

func (t tokenResponse) token() string {
	if t.AccessToken != "" {
		return t.AccessToken
	}
	return t.AccessToken2
}

func (t tokenResponse) ttl() (int64, bool) {
	if v := t.ExpiresIn.Int64(); v != nil {
		return *v, true
	}
	if v := t.ExpiresIn2.Int64(); v != nil {
		return *v, true
	}
	return 0, false
}
