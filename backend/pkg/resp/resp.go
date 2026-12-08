// Package resp 统一响应结构
package resp

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Body struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

func OK(c *gin.Context, data any) { c.JSON(http.StatusOK, Body{Code: 0, Msg: "ok", Data: data}) }

func Fail(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, Body{Code: status, Msg: msg})
}

type Page struct {
	List  any   `json:"list"`
	Total int64 `json:"total"`
}
