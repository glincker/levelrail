"""Handle step-up, missing and rate limited responses by typed error code.

Install the SDK from the checkout first: pip install -e ./sdk/python
"""
import os
import time

from levelrail import APIError, Client, error_codes, is_code

BASE_URL = "https://levelrail.example.com"


def main() -> None:
    client = Client(BASE_URL, os.environ["LEVELRAIL_TOKEN"])
    try:
        apps, _ = client.list_apps(limit=50)
        print(len(apps), "apps")
    except APIError as err:
        if is_code(err, error_codes.STEP_UP_REQUIRED):
            print("ask the user for a fresh step-up proof, then retry")
        elif is_code(err, error_codes.NOT_FOUND):
            print("the resource does not exist")
        elif is_code(err, error_codes.RATE_LIMITED):
            time.sleep(1)
            print("slowed down, retry the call")
        else:
            raise


if __name__ == "__main__":
    main()
