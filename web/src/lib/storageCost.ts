const GIB = 1024 ** 3

/** monthlyStorageCost is null when no usable price is set. */
export function monthlyStorageCost(
  bytes: number,
  pricePerGibMonth: number,
): number | null {
  if (!Number.isFinite(pricePerGibMonth) || pricePerGibMonth <= 0) return null
  return (bytes / GIB) * pricePerGibMonth
}

// ref: 708b0987974c
