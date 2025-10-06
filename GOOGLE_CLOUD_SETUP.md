# Google Cloud Setup Guide

This guide explains how to set up Google Cloud credentials for logging and storage.

## Prerequisites

1. Google Cloud Project with billing enabled
2. Google Cloud CLI installed (optional but recommended)

## Step 1: Create a Service Account

1. Go to [Google Cloud Console](https://console.cloud.google.com/)
2. Navigate to **IAM & Admin** > **Service Accounts**
3. Click **Create Service Account**
4. Enter details:
   - **Name**: `miles-aggregator`
   - **Description**: `Service account for miles aggregator application`
5. Click **Create and Continue**

## Step 2: Grant Permissions

Add these roles to your service account:

- **Cloud Storage Admin** (or Storage Object Admin)
- **Logging Writer**
- **Monitoring Metric Writer** (optional)

## Step 3: Create and Download Key

1. Click on your service account
2. Go to **Keys** tab
3. Click **Add Key** > **Create New Key**
4. Choose **JSON** format
5. Download the file and save it as `google_cloud.json` in your project root

## Step 4: Configure Environment Variables

### Local Development
```bash
# In your .env file
GOOGLE_APPLICATION_CREDENTIALS="./google_cloud.json"
GOOGLE_CLOUD_PROJECT_ID="your-project-id"
GOOGLE_STORAGE_BUCKET="your-bucket-name"
GOOGLE_LOGGING_BUCKET="miles"
```

### Production (Docker/Kubernetes)

#### Option A: Mount as Volume
```yaml
# In your deployment
volumes:
- name: google-credentials
  secret:
    secretName: google-credentials
volumeMounts:
- name: google-credentials
  mountPath: /etc/google
  readOnly: true
```

```bash
# Environment variable
GOOGLE_APPLICATION_CREDENTIALS="/etc/google/key.json"
```

#### Option B: Workload Identity (Recommended for GKE)
```yaml
# In your service account
metadata:
  annotations:
    iam.gke.io/gcp-service-account: miles-aggregator@your-project.iam.gserviceaccount.com
```

## Step 5: Enable APIs

Enable these APIs in your Google Cloud project:

```bash
gcloud services enable logging.googleapis.com
gcloud services enable storage.googleapis.com
```

Or via Console:
1. Go to **APIs & Services** > **Library**
2. Search and enable:
   - **Cloud Logging API**
   - **Cloud Storage API**

## Step 6: Create Storage Bucket

```bash
# Using gcloud CLI
gsutil mb gs://your-bucket-name

# Or via Console: Storage > Browser > Create Bucket
```

## Step 7: Test Configuration

Run the application to test:

```bash
# Test locally
make run

# Check logs in Google Cloud Console
# Go to Logging > Logs Explorer
# Filter by resource.type="global" and logName="projects/your-project/logs/miles"
```

## Security Best Practices

1. **Never commit** `google_cloud.json` to version control
2. **Use least privilege**: Only grant necessary permissions
3. **Rotate keys** regularly (every 90 days recommended)
4. **Use Workload Identity** for Kubernetes deployments
5. **Monitor usage** in Cloud Console

## Troubleshooting

### Common Issues

1. **"credentials file not found"**
   - Check file path in `GOOGLE_APPLICATION_CREDENTIALS`
   - Ensure file exists and is readable

2. **"permission denied"**
   - Verify service account has required roles
   - Check if APIs are enabled

3. **"project not found"**
   - Verify `GOOGLE_CLOUD_PROJECT_ID` is correct
   - Ensure project exists and billing is enabled

### Debug Commands

```bash
# Test authentication
gcloud auth application-default print-access-token

# List available projects
gcloud projects list

# Test storage access
gsutil ls gs://your-bucket-name
```