package main

type Order struct {
	ID string
}

/*
- 接口应该由使用方/调用方定义。这样 基础设施层 依赖业务层
- 如果让业务层直接依赖 MySQLOrderRepo/AliyunSMS 所在的包，或者把接口定义在基础设施包。那么业务层就依赖基础设施层。
- 不过我不太理解 依赖关系的变化，意味着什么
*/

type DBOrder interface {
	FindByID(id string) (Order, error)
	Save(o Order) error
}

type SMSService interface {
	SendPaidNotice(phone, orderID string) error
}

type OrderService struct {
	repo DBOrder
	sms  SMSService
}

func NewOrderService(repo DBOrder, sms SMSService)
