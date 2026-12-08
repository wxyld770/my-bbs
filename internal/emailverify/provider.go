package emailverify

import (
	"context"
	"errors"
	"fmt"

	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	dm "github.com/alibabacloud-go/dm-20151123/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
)

type DirectMail struct {
	client  *dm.Client
	account string
}

type directMailResponseError interface {
	error
	GetStatusCode() *int
	GetRequestId() *string
}

// NewDirectMail uses the Alibaba Cloud credential chain, including an ECS RAM role.
// The role only needs dm:SingleSendMail.
func NewDirectMail(account string) (*DirectMail, error) {
	credential, err := credentials.NewCredential(nil)
	if err != nil {
		return nil, errors.New("无法初始化阿里云发信凭据")
	}
	config := &openapiutil.Config{
		Credential:   credential,
		RegionId:     dara.String("ap-southeast-1"),
		Endpoint:     dara.String("dm.ap-southeast-1.aliyuncs.com"),
		RetryOptions: &dara.RetryOptions{Retryable: false, MaxAttempts: 1},
	}
	client, err := dm.NewClient(config)
	if err != nil {
		return nil, errors.New("无法初始化阿里云邮件推送")
	}
	client.Client.DisableSDKError = dara.Bool(true)
	return &DirectMail{client: client, account: account}, nil
}

func (d *DirectMail) Send(ctx context.Context, email, purpose, code string) (string, error) {
	if ctx.Err() != nil {
		return "", ErrRejected
	}
	var action string
	switch purpose {
	case "bind":
		action = "绑定邮箱"
	case "recover":
		action = "找回野集密码"
	default:
		return "", ErrRejected
	}
	request := (&dm.SingleSendMailRequest{}).SetAccountName(d.account).SetAddressType(1).
		SetToAddress(email).SetReplyToAddress(false).SetFromAlias("野集").
		SetSubject("野集 · " + action + "验证码").
		SetTextBody(fmt.Sprintf("你的%s验证码是 %s，5 分钟内有效。若非本人操作，请忽略此邮件。", action, code))
	result, err := d.client.SingleSendMailWithOptions(request, &dara.RuntimeOptions{
		Autoretry: dara.Bool(false), MaxAttempts: dara.Int(1),
		ConnectTimeout: dara.Int(2500), ReadTimeout: dara.Int(5000),
	})
	if err != nil {
		var responseErr directMailResponseError
		if errors.As(err, &responseErr) {
			status := dara.IntValue(responseErr.GetStatusCode())
			id := dara.StringValue(responseErr.GetRequestId())
			switch status {
			case 400, 401, 403, 404, 429:
				return id, ErrRejected
			}
			return id, errors.New("邮件服务商受理结果未知")
		}
		// SDK transport errors may include the request URL and its OTP.
		return "", errors.New("邮件服务商受理结果未知")
	}
	if result == nil || result.Body == nil || dara.StringValue(result.Body.RequestId) == "" {
		return "", errors.New("邮件服务商未返回受理编号")
	}
	return *result.Body.RequestId, nil
}
