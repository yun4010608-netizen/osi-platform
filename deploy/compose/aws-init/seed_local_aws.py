"""로컬 moto 서버에 State 버킷과 잠금 테이블을 만든다 (docker compose 의 aws-init 이 moto 이미지의 Python·boto3 로 돌린다).

moto 는 데이터를 메모리에만 두므로 컨테이너를 다시 띄울 때마다 실행한다. 이미 있으면 그대로 둔다.
통합 시험(apps/server/itest/run.sh)은 같은 일을 osi-itest-fakes -seed-aws 로 한다.
"""

from __future__ import annotations

import argparse

import boto3
from botocore.exceptions import ClientError

REGION = "ap-northeast-2"
STATE_BUCKET = "osi-platform-state"
LOCK_TABLE = "osi-platform-locks"


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--endpoint", default="http://localhost:5050")
    args = parser.parse_args()
    kw = dict(
        endpoint_url=args.endpoint,
        region_name=REGION,
        aws_access_key_id="test",
        aws_secret_access_key="test",
    )

    s3 = boto3.client("s3", **kw)
    try:
        s3.create_bucket(Bucket=STATE_BUCKET, CreateBucketConfiguration={"LocationConstraint": REGION})
    except ClientError as exc:
        if exc.response["Error"]["Code"] != "BucketAlreadyOwnedByYou":
            raise
    s3.put_bucket_versioning(Bucket=STATE_BUCKET, VersioningConfiguration={"Status": "Enabled"})

    ddb = boto3.client("dynamodb", **kw)
    try:
        ddb.create_table(
            TableName=LOCK_TABLE,
            KeySchema=[{"AttributeName": "LockID", "KeyType": "HASH"}],
            AttributeDefinitions=[{"AttributeName": "LockID", "AttributeType": "S"}],
            BillingMode="PAY_PER_REQUEST",
        )
    except ClientError as exc:
        if exc.response["Error"]["Code"] != "ResourceInUseException":
            raise
    print(f"준비 완료: s3://{STATE_BUCKET} (버전 관리), dynamodb:{LOCK_TABLE}")


if __name__ == "__main__":
    main()
