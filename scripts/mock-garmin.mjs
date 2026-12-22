#!/usr/bin/env node
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// A local stub of the Garmin Connect Personal API for development.
//
// It serves the paths and payload shapes recorded in docs/garmin-integration.md
// so the worker can be exercised without a Garmin account. Every value below is
// synthetic — this is NOT Garmin data, and it is never committed as a fixture.
//
//   node scripts/mock-garmin.mjs
//   GARMIN_ENABLED=true GARMIN_BASE_URL=http://host.docker.internal:9099
//
// The stub accepts any API key.

import http from 'node:http'

const PORT = Number(process.env.MOCK_GARMIN_PORT ?? 9099)

const iso = (d) => d.toISOString().slice(0, 10)
const today = new Date()
const yesterday = new Date(Date.now() - 86_400_000)

function send(res, status, body) {
  const payload = JSON.stringify(body)
  res.writeHead(status, { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(payload) })
  res.end(payload)
}

const activities = [
  {
    activityId: 900001,
    activityName: 'Synthetic Tempo Run',
    startTimeGMT: `${iso(today)} 05:30:00`,
    startTimeLocal: `${iso(today)} 12:30:00`,
    beginTimestamp: Date.parse(`${iso(today)}T05:30:00Z`),
    distance: 12000.0,
    duration: 3300.0,
    elapsedDuration: 3400.0,
    movingDuration: 3250.0,
    elevationGain: 85.0,
    calories: 820.0,
    averageHR: 158.0,
    maxHR: 176.0,
    avgPower: 245.0,
    normPower: 258.0,
    aerobicTrainingEffect: 3.8,
    anaerobicTrainingEffect: 1.2,
    trainingStressScore: 92.5,
    vO2MaxValue: 52.0,
    steps: 11200,
    activityType: { typeKey: 'running' },
    eventType: { typeKey: 'training' },
  },
  {
    activityId: 900002,
    activityName: 'Synthetic Easy Ride',
    startTimeGMT: `${iso(yesterday)} 16:10:00`,
    startTimeLocal: `${iso(yesterday)} 23:10:00`,
    beginTimestamp: Date.parse(`${iso(yesterday)}T16:10:00Z`),
    distance: 30500.0,
    duration: 4200.0,
    averageHR: 121.0,
    maxHR: 143.0,
    calories: 640.0,
    activityType: { typeKey: 'cycling' },
    eventType: { typeKey: 'uncategorized' },
  },
]

const server = http.createServer((req, res) => {
  const url = new URL(req.url, `http://localhost:${PORT}`)
  const path = url.pathname

  if (path === '/personalapitoken-service/personal-api/personal-api-key/token') {
    if (req.method !== 'POST') return send(res, 405, { message: 'POST only' })
    if (!(req.headers.authorization ?? '').startsWith('ApiKey ')) {
      return send(res, 401, { message: 'missing api key' })
    }
    // The real endpoint returns a bare JWT as text/plain and answers 406 when a
    // caller insists on JSON. Mirroring that keeps the stub honest.
    if (req.headers.accept === 'application/json') {
      res.writeHead(406)
      return res.end()
    }
    const b64url = (o) => Buffer.from(JSON.stringify(o)).toString('base64url')
    const jwt = [
      b64url({ alg: 'HS256', typ: 'JWT' }),
      b64url({ sub: 'mock-athlete', exp: Math.floor(Date.now() / 1000) + 86_400 }),
      'mock-signature-not-verified',
    ].join('.')
    res.writeHead(200, { 'Content-Type': 'text/plain', 'Content-Length': Buffer.byteLength(jwt) })
    return res.end(jwt)
  }

  if (!(req.headers.authorization ?? '').startsWith('Bearer ')) {
    return send(res, 401, { message: 'missing bearer token' })
  }

  if (path.startsWith('/activitylist-service/activities/search/activities')) {
    return send(res, 200, activities)
  }

  if (path.startsWith('/activity-service/activity/')) {
    const id = Number(path.split('/').pop())
    return send(res, 200, {
      activityId: id,
      activityName: 'Synthetic activity',
      metadataDTO: { manufacturer: 'GARMIN', lapCount: 2 },
      splitSummaries: [
        { startTimeGMT: `${iso(today)} 05:30:00`, distance: 6000, duration: 1650, averageHR: 156 },
        { startTimeGMT: `${iso(today)} 05:57:30`, distance: 6000, duration: 1650, averageHR: 160 },
      ],
    })
  }

  if (path === '/usersummary-service/usersummary/daily') {
    const date = url.searchParams.get('calendarDate')
    return send(res, 200, {
      calendarDate: date,
      totalSteps: 11842,
      dailyStepGoal: 10000,
      totalDistanceMeters: 9200,
      totalKilocalories: 2410,
      activeKilocalories: 720,
      bmrKilocalories: 1690,
      restingHeartRate: 51,
      minHeartRate: 44,
      maxHeartRate: 176,
      averageStressLevel: 28,
      maxStressLevel: 71,
      stressQualifier: 'BALANCED',
      bodyBatteryChargedValue: 62,
      bodyBatteryDrainedValue: 58,
      bodyBatteryHighestValue: 91,
      bodyBatteryLowestValue: 24,
      bodyBatteryAtWakeTime: 78,
      averageSpo2: 96.2,
      lowestSpo2: 91,
      avgWakingRespirationValue: 14.1,
      moderateIntensityMinutes: 34,
      vigorousIntensityMinutes: 18,
      floorsAscended: 11,
      hydrationValueInML: 1900,
    })
  }

  if (path === '/sleep-service/sleep/dailySleepSummariesByDate') {
    return send(res, 200, [
      {
        calendarDate: iso(yesterday),
        sleepTimeSeconds: 26400,
        deepSleepSeconds: 5700,
        lightSleepSeconds: 12900,
        remSleepSeconds: 6300,
        awakeSleepSeconds: 1500,
        awakeCount: 3,
        averageSpO2Value: 96.0,
        lowestSpO2Value: 92,
        averageRespirationValue: 14.4,
        avgSleepStress: 17.0,
        // Epoch millis, as the live API actually sends them (the specification
        // says string). The stub mirrors reality, not the schema.
        sleepStartTimestampGMT: Date.parse(`${iso(yesterday)}T22:05:00Z`),
        sleepEndTimestampGMT: Date.parse(`${iso(today)}T05:25:00Z`),
      },
    ])
  }

  if (path.startsWith('/hrv-service/hrv/daily/')) {
    return send(res, 200, {
      userProfilePk: 1,
      hrvSummaries: [
        {
          calendarDate: iso(yesterday),
          lastNightAvg: 63,
          weeklyAvg: 61,
          lastNight5MinHigh: 82,
          status: 'BALANCED',
          feedbackPhrase: 'Within your baseline',
          baseline: { lowUpper: 44, balancedLow: 50, balancedUpper: 72, markerValue: 63.0 },
        },
      ],
    })
  }

  if (path.startsWith('/weight-service/weight/range/')) {
    return send(res, 200, {
      dailyWeightSummaries: [
        {
          summaryDate: iso(yesterday),
          numOfWeightEntries: 1,
          minWeight: 81400,
          maxWeight: 81400,
          allWeightMetrics: [{ weight: 81400, calendarDate: iso(yesterday) }],
        },
      ],
    })
  }

  return send(res, 404, { message: 'not found', path })
})

server.listen(PORT, () => {
  console.log(`mock Garmin API on http://localhost:${PORT} (synthetic data only)`)
})
