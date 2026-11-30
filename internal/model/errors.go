package model

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrorType is a catalogued business error. Infrastructure failures stay as
// ordinary Go errors and are not this type.
type ErrorType struct {
	EN         string
	FA         string
	Args       []any
	ErrorCode  int
	StatusCode int
}

var (
	ErrInvalidRequestBody = ErrorType{
		EN: "Invalid request body", FA: "بدنه درخواست نامعتبر است",
		ErrorCode: 101, StatusCode: http.StatusBadRequest,
	}
	ErrJSONObjectRequired = ErrorType{
		EN: "JSON body must be an object", FA: "بدنه JSON باید یک شیء باشد",
		ErrorCode: 102, StatusCode: http.StatusBadRequest,
	}
	ErrInvalidID = ErrorType{
		EN: "%s must match [A-Za-z0-9][A-Za-z0-9._:-]{0,127}", FA: "%s باید با الگوی شناسه معتبر باشد",
		ErrorCode: 103, StatusCode: http.StatusBadRequest,
	}
	ErrIdempotencyKeyMissing = ErrorType{
		EN: "Idempotency-Key header is required", FA: "هدر Idempotency-Key الزامی است",
		ErrorCode: 104, StatusCode: http.StatusBadRequest,
	}
	ErrCustomerNameInvalid = ErrorType{
		EN: "Customer name is required and must be at most 200 characters", FA: "نام مشتری الزامی است و حداکثر ۲۰۰ کاراکتر دارد",
		ErrorCode: 105, StatusCode: http.StatusBadRequest,
	}
	ErrRegionNameInvalid = ErrorType{
		EN: "Region name is required and must be at most 200 characters", FA: "نام منطقه الزامی است و حداکثر ۲۰۰ کاراکتر دارد",
		ErrorCode: 106, StatusCode: http.StatusBadRequest,
	}
	ErrInvalidResourceKind = ErrorType{
		EN: "Invalid resource kind %s", FA: "نوع منبع %s نامعتبر است",
		ErrorCode: 107, StatusCode: http.StatusBadRequest,
	}
	ErrInvalidSupplyMode = ErrorType{
		EN: "Invalid supply mode", FA: "حالت عرضه نامعتبر است",
		ErrorCode: 108, StatusCode: http.StatusBadRequest,
	}
	ErrPoolQuantumInvalid = ErrorType{
		EN: "Pool quantum cannot be negative", FA: "کوانتوم استخر نمی‌تواند منفی باشد",
		ErrorCode: 109, StatusCode: http.StatusBadRequest,
	}
	ErrPoolTotalInvalid = ErrorType{
		EN: "Pool total cannot be negative", FA: "ظرفیت کل استخر نمی‌تواند منفی باشد",
		ErrorCode: 111, StatusCode: http.StatusBadRequest,
	}
	ErrProductCodeInvalid = ErrorType{
		EN: "Product code is required and must be at most 128 characters", FA: "کد محصول الزامی است و حداکثر ۱۲۸ کاراکتر دارد",
		ErrorCode: 112, StatusCode: http.StatusBadRequest,
	}
	ErrProductNameInvalid = ErrorType{
		EN: "Product name is required and must be at most 200 characters", FA: "نام محصول الزامی است و حداکثر ۲۰۰ کاراکتر دارد",
		ErrorCode: 113, StatusCode: http.StatusBadRequest,
	}
	ErrHoldTTLInvalid = ErrorType{
		EN: "Hold TTL must be between 1 second and 24 hours", FA: "مدت رزرو باید بین ۱ ثانیه و ۲۴ ساعت باشد",
		ErrorCode: 114, StatusCode: http.StatusBadRequest,
	}
	ErrSalesLimitInvalid = ErrorType{
		EN: "Sales limit must be between 1 and 2147483647 when set", FA: "سقف فروش در صورت تنظیم باید بین ۱ و ۲۱۴۷۴۸۳۶۴۷ باشد",
		ErrorCode: 115, StatusCode: http.StatusBadRequest,
	}
	ErrProductResourceRequired = ErrorType{
		EN: "A product must consume at least one resource", FA: "محصول باید حداقل یک منبع مصرف کند",
		ErrorCode: 116, StatusCode: http.StatusBadRequest,
	}
	ErrTooManyResources = ErrorType{
		EN: "A product cannot list more than 16 resources", FA: "محصول نمی‌تواند بیش از ۱۶ منبع داشته باشد",
		ErrorCode: 117, StatusCode: http.StatusBadRequest,
	}
	ErrUnknownRequirementKind = ErrorType{
		EN: "Product requirement has an unknown resource kind", FA: "نیاز محصول نوع منبع ناشناخته دارد",
		ErrorCode: 118, StatusCode: http.StatusBadRequest,
	}
	ErrRequirementAmountInvalid = ErrorType{
		EN: "Product requirement amount must be positive", FA: "مقدار نیاز محصول باید مثبت باشد",
		ErrorCode: 119, StatusCode: http.StatusBadRequest,
	}
	ErrDuplicateRequirement = ErrorType{
		EN: "Product lists resource %s more than once", FA: "محصول منبع %s را بیش از یک بار دارد",
		ErrorCode: 120, StatusCode: http.StatusBadRequest,
	}
	ErrQuantityInvalid = ErrorType{
		EN: "Quantity must be between 1 and 1000", FA: "تعداد باید بین ۱ و ۱۰۰۰ باشد",
		ErrorCode: 121, StatusCode: http.StatusBadRequest,
	}
	ErrAmountOverflow = ErrorType{
		EN: "Requested amount overflows", FA: "مقدار درخواست‌شده سرریز می‌شود",
		ErrorCode: 122, StatusCode: http.StatusBadRequest,
	}
	ErrMetadataTooLarge = ErrorType{
		EN: "Metadata cannot contain more than 20 entries", FA: "فراداده نمی‌تواند بیش از ۲۰ مورد داشته باشد",
		ErrorCode: 123, StatusCode: http.StatusBadRequest,
	}
	ErrMetadataKeyInvalid = ErrorType{
		EN: "Metadata keys must be 1-64 characters without whitespace", FA: "کلید فراداده باید ۱ تا ۶۴ کاراکتر و بدون فاصله باشد",
		ErrorCode: 124, StatusCode: http.StatusBadRequest,
	}
	ErrMetadataValueInvalid = ErrorType{
		EN: "Metadata values must be at most 256 characters", FA: "مقدار فراداده حداکثر ۲۵۶ کاراکتر است",
		ErrorCode: 125, StatusCode: http.StatusBadRequest,
	}
	ErrCustomerNotFound = ErrorType{
		EN: "Customer not found", FA: "مشتری یافت نشد",
		ErrorCode: 126, StatusCode: http.StatusNotFound,
	}
	ErrProductNotFound = ErrorType{
		EN: "Product not found", FA: "محصول یافت نشد",
		ErrorCode: 127, StatusCode: http.StatusNotFound,
	}
	ErrRegionNotFound = ErrorType{
		EN: "Region not found", FA: "منطقه یافت نشد",
		ErrorCode: 128, StatusCode: http.StatusNotFound,
	}
	ErrPoolNotFound = ErrorType{
		EN: "Resource pool not found", FA: "استخر منبع یافت نشد",
		ErrorCode: 129, StatusCode: http.StatusNotFound,
	}
	ErrAllocationNotFound = ErrorType{
		EN: "Allocation not found", FA: "تخصیص یافت نشد",
		ErrorCode: 130, StatusCode: http.StatusNotFound,
	}
	ErrConflict = ErrorType{
		EN: "%s already exists", FA: "%s از قبل وجود دارد",
		ErrorCode: 131, StatusCode: http.StatusConflict,
	}
	ErrIdempotencyConflict = ErrorType{
		EN: "Idempotency key was already used for a different request", FA: "کلید یکتا قبلاً برای درخواست دیگری استفاده شده است",
		ErrorCode: 132, StatusCode: http.StatusConflict,
	}
	ErrClientRequestConflict = ErrorType{
		EN: "client_request_id was already used for a different request", FA: "شناسه درخواست کلاینت قبلاً برای درخواست دیگری استفاده شده است",
		ErrorCode: 133, StatusCode: http.StatusConflict,
	}
	ErrInsufficientCapacity = ErrorType{
		EN: "Not enough %s capacity in region %s (available %d, requested %d)", FA: "ظرفیت %s در منطقه %s کافی نیست (موجود %d، درخواست %d)",
		ErrorCode: 134, StatusCode: http.StatusConflict,
	}
	ErrCannotCommit = ErrorType{
		EN: "Cannot commit allocation in status %s", FA: "نهایی کردن تخصیص در وضعیت %s ممکن نیست",
		ErrorCode: 135, StatusCode: http.StatusConflict,
	}
	ErrCannotCancel = ErrorType{
		EN: "Cannot cancel allocation in status %s", FA: "لغو تخصیص در وضعیت %s ممکن نیست",
		ErrorCode: 136, StatusCode: http.StatusConflict,
	}
	ErrCannotExpire = ErrorType{
		EN: "Cannot expire allocation in status %s", FA: "منقضی کردن تخصیص در وضعیت %s ممکن نیست",
		ErrorCode: 137, StatusCode: http.StatusConflict,
	}
	ErrCannotRelease = ErrorType{
		EN: "Cannot release allocation in status %s", FA: "آزاد کردن تخصیص در وضعیت %s ممکن نیست",
		ErrorCode: 138, StatusCode: http.StatusConflict,
	}
	ErrReleaseWhileProvisioning = ErrorType{
		EN: "Cannot release committed allocation while provisioning may still succeed", FA: "تا مشخص شدن نتیجه پروویژن نمی‌توان تخصیص نهایی‌شده را آزاد کرد",
		ErrorCode: 139, StatusCode: http.StatusConflict,
	}
	ErrHoldExpired = ErrorType{
		EN: "The capacity hold %s expired before it was finalized", FA: "رزرو ظرفیت %s قبل از نهایی شدن منقضی شد",
		ErrorCode: 140, StatusCode: http.StatusConflict,
	}
	ErrPoolTotalBelowUsage = ErrorType{
		EN: "Pool total cannot drop below reserved plus allocated capacity for %s/%s", FA: "ظرفیت کل استخر %s/%s نمی‌تواند از مجموع رزرو و تخصیص کمتر شود",
		ErrorCode: 141, StatusCode: http.StatusConflict,
	}
	ErrQuotaExceeded = ErrorType{
		EN: "Customer contract quota exceeded for %s in region %s (limit %d, used %d, requested %d)", FA: "سهمیه قرارداد برای %s در منطقه %s تمام شده است (سقف %d، مصرف %d، درخواست %d)",
		ErrorCode: 142, StatusCode: http.StatusUnprocessableEntity,
	}
	ErrProductQuotaExceeded = ErrorType{
		EN: "Customer contract quota exceeded for product %s (limit %d, used %d, requested %d)", FA: "سهمیه قرارداد برای محصول %s تمام شده است (سقف %d، مصرف %d، درخواست %d)",
		ErrorCode: 143, StatusCode: http.StatusUnprocessableEntity,
	}
	ErrSalesLimitReached = ErrorType{
		EN: "Product sales limit reached for %s (limit %d, requested %d)", FA: "سقف فروش محصول %s پر شده است (سقف %d، درخواست %d)",
		ErrorCode: 144, StatusCode: http.StatusUnprocessableEntity,
	}
	ErrProductInactive = ErrorType{
		EN: "Product is not on sale", FA: "محصول در حال فروش نیست",
		ErrorCode: 145, StatusCode: http.StatusUnprocessableEntity,
	}
	ErrProductNotInContract = ErrorType{
		EN: "Product is not included in the customer contract", FA: "محصول در قرارداد مشتری نیست",
		ErrorCode: 146, StatusCode: http.StatusUnprocessableEntity,
	}
	ErrResourceNotInContract = ErrorType{
		EN: "Resource %s is not included in the customer contract", FA: "منبع %s در قرارداد مشتری نیست",
		ErrorCode: 147, StatusCode: http.StatusUnprocessableEntity,
	}
	ErrWalletDeclined = ErrorType{
		EN: "Wallet did not reserve a charge for this allocation", FA: "کیف پول شارژ این تخصیص را رزرو نکرد",
		ErrorCode: 148, StatusCode: http.StatusUnprocessableEntity,
	}
	ErrPoolNotConfigured = ErrorType{
		EN: "Resource pool %s is not configured in region %s", FA: "استخر %s در منطقه %s پیکربندی نشده است",
		ErrorCode: 149, StatusCode: http.StatusUnprocessableEntity,
	}
	ErrQuantumMismatch = ErrorType{
		EN: "Discrete resource %s must be requested in whole quanta", FA: "منبع گسسته %s باید مضرب کوانتوم درخواست شود",
		ErrorCode: 150, StatusCode: http.StatusBadRequest,
	}
	ErrNoPoolForProduct = ErrorType{
		EN: "No %s pool in region %s", FA: "استخر %s در منطقه %s وجود ندارد",
		ErrorCode: 151, StatusCode: http.StatusBadRequest,
	}
	ErrDuplicateResourceQuota = ErrorType{
		EN: "Duplicate resource quota for %s", FA: "سهمیه منبع %s تکراری است",
		ErrorCode: 152, StatusCode: http.StatusBadRequest,
	}
	ErrDuplicateProductQuota = ErrorType{
		EN: "Duplicate product quota for %s", FA: "سهمیه محصول %s تکراری است",
		ErrorCode: 153, StatusCode: http.StatusBadRequest,
	}
	ErrResourceQuotaNegative = ErrorType{
		EN: "Resource quota cannot be negative", FA: "سهمیه منبع نمی‌تواند منفی باشد",
		ErrorCode: 154, StatusCode: http.StatusBadRequest,
	}
	ErrProductQuotaRange = ErrorType{
		EN: "Product quota must be between 0 and 2147483647", FA: "سهمیه محصول باید بین ۰ و ۲۱۴۷۴۸۳۶۴۷ باشد",
		ErrorCode: 155, StatusCode: http.StatusBadRequest,
	}
	ErrUnknownContractKind = ErrorType{
		EN: "Contract contains an unknown resource kind", FA: "قرارداد نوع منبع ناشناخته دارد",
		ErrorCode: 156, StatusCode: http.StatusBadRequest,
	}
	ErrInvalidCapacityCursor = ErrorType{
		EN: "Invalid capacity cursor", FA: "مکان‌نمای ظرفیت نامعتبر است",
		ErrorCode: 157, StatusCode: http.StatusBadRequest,
	}
	ErrInvalidCursor = ErrorType{
		EN: "Invalid cursor", FA: "مکان‌نما نامعتبر است",
		ErrorCode: 158, StatusCode: http.StatusBadRequest,
	}
	ErrUnknownStatus = ErrorType{
		EN: "Unknown status", FA: "وضعیت ناشناخته است",
		ErrorCode: 159, StatusCode: http.StatusBadRequest,
	}
	ErrUnknownLifecycle = ErrorType{
		EN: "Unknown lifecycle operation", FA: "عملیات چرخه عمر ناشناخته است",
		ErrorCode: 160, StatusCode: http.StatusBadRequest,
	}
	ErrSweepLimit = ErrorType{
		EN: "Sweep limit must not exceed 1000", FA: "سقف جاروب نباید بیش از ۱۰۰۰ باشد",
		ErrorCode: 161, StatusCode: http.StatusBadRequest,
	}
	ErrPageLimit = ErrorType{
		EN: "Invalid page limit", FA: "اندازه صفحه نامعتبر است",
		ErrorCode: 162, StatusCode: http.StatusBadRequest,
	}
	ErrTotalRequired = ErrorType{
		EN: "Total is required", FA: "مقدار کل الزامی است",
		ErrorCode: 163, StatusCode: http.StatusBadRequest,
	}
	ErrEmptyPatch = ErrorType{
		EN: "PATCH must contain at least one supported field", FA: "بدنه به‌روزرسانی باید حداقل یک فیلد پشتیبانی‌شده داشته باشد",
		ErrorCode: 164, StatusCode: http.StatusBadRequest,
	}
	ErrUnknownProductField = ErrorType{
		EN: "Unknown product field %s", FA: "فیلد محصول %s ناشناخته است",
		ErrorCode: 165, StatusCode: http.StatusBadRequest,
	}
	ErrActiveNull = ErrorType{
		EN: "Active cannot be null", FA: "فیلد active نمی‌تواند null باشد",
		ErrorCode: 166, StatusCode: http.StatusBadRequest,
	}
	ErrActiveBoolean = ErrorType{
		EN: "Active must be a boolean", FA: "فیلد active باید بولی باشد",
		ErrorCode: 167, StatusCode: http.StatusBadRequest,
	}
	ErrHoldTTLNull = ErrorType{
		EN: "hold_ttl_seconds cannot be null", FA: "فیلد hold_ttl_seconds نمی‌تواند null باشد",
		ErrorCode: 168, StatusCode: http.StatusBadRequest,
	}
	ErrHoldTTLInteger = ErrorType{
		EN: "hold_ttl_seconds must be an integer", FA: "فیلد hold_ttl_seconds باید عدد صحیح باشد",
		ErrorCode: 169, StatusCode: http.StatusBadRequest,
	}
	ErrSalesLimitType = ErrorType{
		EN: "sales_limit must be an integer or null", FA: "فیلد sales_limit باید عدد صحیح یا null باشد",
		ErrorCode: 170, StatusCode: http.StatusBadRequest,
	}
	ErrContractQuotasRequired = ErrorType{
		EN: "resource_quotas and product_quotas are required; use empty arrays for an empty contract", FA: "resource_quotas و product_quotas الزامی هستند؛ برای قرارداد خالی آرایه خالی بفرستید",
		ErrorCode: 171, StatusCode: http.StatusBadRequest,
	}
	ErrReferencedRecordMissing = ErrorType{
		EN: "Referenced record does not exist", FA: "رکورد ارجاع‌شده وجود ندارد",
		ErrorCode: 172, StatusCode: http.StatusNotFound,
	}
	ErrResourceUsageUnderflow = ErrorType{
		EN: "Resource usage underflow for %s", FA: "مصرف منبع %s کمتر از صفر شد",
		ErrorCode: 173, StatusCode: http.StatusInternalServerError,
	}
	ErrProductUsageUnderflow = ErrorType{
		EN: "Product usage underflow for %s", FA: "مصرف محصول %s کمتر از صفر شد",
		ErrorCode: 174, StatusCode: http.StatusInternalServerError,
	}
	ErrProductSalesUnderflow = ErrorType{
		EN: "Product sales underflow for %s", FA: "شمارنده فروش محصول %s کمتر از صفر شد",
		ErrorCode: 175, StatusCode: http.StatusInternalServerError,
	}
	ErrPoolCounterInvalid = ErrorType{
		EN: "Invalid pool counter", FA: "شمارنده استخر نامعتبر است",
		ErrorCode: 176, StatusCode: http.StatusInternalServerError,
	}
	ErrCapacityTransferInvalid = ErrorType{
		EN: "Invalid capacity transfer amount", FA: "مقدار انتقال ظرفیت نامعتبر است",
		ErrorCode: 177, StatusCode: http.StatusInternalServerError,
	}
	ErrReservedCapacityMissing = ErrorType{
		EN: "Reserved capacity is missing for %s in region %s", FA: "ظرفیت رزروشده %s در منطقه %s موجود نیست",
		ErrorCode: 178, StatusCode: http.StatusInternalServerError,
	}
	ErrPoolCounterRefused = ErrorType{
		EN: "Pool counter refused the update for %s in region %s", FA: "شمارنده استخر به‌روزرسانی %s در منطقه %s را نپذیرفت",
		ErrorCode: 179, StatusCode: http.StatusInternalServerError,
	}
	ErrDatabaseConstraint = ErrorType{
		EN: "Database constraint refused the capacity update", FA: "قید پایگاه داده به‌روزرسانی ظرفیت را نپذیرفت",
		ErrorCode: 180, StatusCode: http.StatusInternalServerError,
	}
	ErrRequestTimeout = ErrorType{
		EN: "Request timed out", FA: "زمان درخواست به پایان رسید",
		ErrorCode: 181, StatusCode: http.StatusGatewayTimeout,
	}
	ErrServiceBusy = ErrorType{
		EN: "Service temporarily unavailable. Retry with the same idempotency key.", FA: "سرویس موقتاً در دسترس نیست. با همان کلید یکتا دوباره تلاش کنید.",
		ErrorCode: 182, StatusCode: http.StatusServiceUnavailable,
	}
	ErrInternalServerError = ErrorType{
		EN: "Internal server error", FA: "خطای داخلی سرور",
		ErrorCode: 183, StatusCode: http.StatusInternalServerError,
	}
	ErrInternalActor = ErrorType{
		EN: "This actor cannot release an allocation", FA: "این فراخواننده نمی‌تواند تخصیص را آزاد کند",
		ErrorCode: 184, StatusCode: http.StatusForbidden,
	}
)

// Error implements the error interface for ErrorType.
func (e ErrorType) Error() string {
	if len(e.Args) > 0 {
		return fmt.Sprintf(e.FA, e.Args...)
	}
	return e.FA
}

// WithArgs returns a new ErrorType with the given arguments.
func (e ErrorType) WithArgs(args ...any) ErrorType {
	next := e
	next.Args = args
	return next
}

type ErrorResponse struct {
	Code  int    `json:"code"`
	Error string `json:"error"`
}

// GetErrorResponse converts an error to an ErrorResponse and appropriate HTTP status.
func GetErrorResponse(err error, lang string) (ErrorResponse, int) {
	var et ErrorType
	if errors.As(err, &et) && et.ErrorCode != 0 {
		return responseFor(et, lang)
	}

	return ErrorResponse{
		Code:  ErrInternalServerError.ErrorCode,
		Error: getMsg(ErrInternalServerError, lang),
	}, ErrInternalServerError.StatusCode
}

func responseFor(errType ErrorType, lang string) (ErrorResponse, int) {
	message := getMsg(errType, lang)
	if len(errType.Args) > 0 {
		message = fmt.Sprintf(message, errType.Args...)
	}
	return ErrorResponse{Code: errType.ErrorCode, Error: message}, errType.StatusCode
}

func getMsg(err ErrorType, lang string) string {
	switch lang {
	case "fa":
		return err.FA
	case "en":
		return err.EN
	default:
		return err.FA
	}
}

func IsCustomError(err error) bool {
	var et ErrorType
	return errors.As(err, &et) && et.ErrorCode != 0
}

// ClientError reports a catalogued 4xx failure that should be stored and committed.
func ClientError(err error) (ErrorType, bool) {
	if err == nil {
		return ErrorType{}, false
	}
	var et ErrorType
	if !errors.As(err, &et) || et.ErrorCode == 0 {
		return ErrorType{}, false
	}
	if et.StatusCode < 400 || et.StatusCode >= 500 {
		return ErrorType{}, false
	}
	return et, true
}
